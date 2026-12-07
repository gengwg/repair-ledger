package slackbridge

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"repair-ledger/internal/domain"
	"repair-ledger/internal/httpapi"
	"repair-ledger/internal/store"
)

func TestLedgerClientRealAPI(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "ledger.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	created, err := db.Create(t.Context(), "test-actor", "create-1", ledgerEditable())
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(httpapi.New(db, nil, time.Now))
	t.Cleanup(server.Close)
	client := newTestLedgerClient(t, server.URL, time.Second)

	got, err := client.Case(t.Context(), created.ID)
	if err != nil {
		t.Fatalf("Case returned error: %v", err)
	}
	if got.ID != created.ID || got.Summary != created.Summary || got.Revision != created.Revision {
		t.Fatalf("unexpected snapshot: %#v", got)
	}
	if got.Site != "example-site-a" || got.ContractingProvider != "example-vendor" ||
		got.Owner != "example-owner" || got.NextAction != "Arrange repair" {
		t.Fatalf("snapshot did not preserve card fields: %#v", got)
	}

	_, err = client.Case(t.Context(), "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa")
	if !errors.Is(err, ErrCaseNotFound) {
		t.Fatalf("got %v, want ErrCaseNotFound", err)
	}
}

func TestLedgerClientResponseValidation(t *testing.T) {
	valid := fmt.Sprintf(`{"id":%q,"summary":"Synthetic case","revision":1,"updatedAt":"2030-01-01T00:00:00Z"}`, testCaseID)
	tests := []struct {
		name         string
		status       int
		body         string
		wantNotFound bool
	}{
		{name: "malformed JSON", status: http.StatusOK, body: `{"id":`},
		{name: "trailing JSON", status: http.StatusOK, body: valid + `{}`},
		{name: "wrong case", status: http.StatusOK, body: `{"id":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","revision":1}`},
		{name: "zero revision", status: http.StatusOK, body: fmt.Sprintf(`{"id":%q,"revision":0}`, testCaseID)},
		{name: "server error", status: http.StatusInternalServerError, body: "private-response-body"},
		{name: "not found", status: http.StatusNotFound, body: "private-response-body", wantNotFound: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			}))
			t.Cleanup(server.Close)
			client := newTestLedgerClient(t, server.URL, time.Second)
			_, err := client.Case(t.Context(), testCaseID)
			if err == nil {
				t.Fatal("expected response to be rejected")
			}
			if tt.wantNotFound && !errors.Is(err, ErrCaseNotFound) {
				t.Fatalf("got %v, want ErrCaseNotFound", err)
			}
			if !tt.wantNotFound && errors.Is(err, ErrCaseNotFound) {
				t.Fatalf("unexpected ErrCaseNotFound: %v", err)
			}
			if strings.Contains(err.Error(), "private-response-body") {
				t.Fatal("error contained the response body")
			}
		})
	}
}

func TestLedgerClientRejectsOversizedResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(fmt.Sprintf(`{"id":%q,"revision":1,"padding":"`, testCaseID)))
		_, _ = w.Write([]byte(strings.Repeat("a", 1<<20)))
		_, _ = w.Write([]byte(`"}`))
	}))
	t.Cleanup(server.Close)
	client := newTestLedgerClient(t, server.URL, time.Second)
	if _, err := client.Case(t.Context(), testCaseID); !errors.Is(err, ErrInvalidLedgerResponse) {
		t.Fatalf("got %v, want ErrInvalidLedgerResponse", err)
	}
}

func TestLedgerClientDoesNotFollowRedirects(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		http.Redirect(w, r, "http://example.com/redirected", http.StatusFound)
	}))
	t.Cleanup(server.Close)
	client := newTestLedgerClient(t, server.URL, time.Second)
	if _, err := client.Case(t.Context(), testCaseID); err == nil {
		t.Fatal("expected redirect response to be rejected")
	}
	if got := requests.Load(); got != 1 {
		t.Fatalf("got %d requests, want only the original", got)
	}
}

func TestLedgerClientTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	t.Cleanup(server.Close)
	client := newTestLedgerClient(t, server.URL, 20*time.Millisecond)
	if _, err := client.Case(t.Context(), testCaseID); err == nil {
		t.Fatal("expected client timeout")
	}
}

func TestLedgerClientProjectsOnlySnapshotFields(t *testing.T) {
	body := fmt.Sprintf(`{
		"id":%q,"summary":"Synthetic case","revision":2,
		"assets":[{"machineHint":"do-not-project"}],
		"events":[{"summary":"do-not-project"}],
		"externalRefs":[{"ticketId":"do-not-project"}],
		"description":"do-not-project",
		"futureField":"ignored"
	}`, testCaseID)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	client := newTestLedgerClient(t, server.URL, time.Second)
	item, err := client.Case(t.Context(), testCaseID)
	if err != nil {
		t.Fatalf("Case returned error: %v", err)
	}
	encoded, err := json.Marshal(item)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "do-not-project") || strings.Contains(string(encoded), "futureField") {
		t.Fatalf("snapshot projected excluded fields: %s", encoded)
	}
}

func TestNewLedgerClientRejectsInvalidConfiguration(t *testing.T) {
	if _, err := NewLedgerClient(nil, &http.Client{}); err == nil {
		t.Fatal("expected nil URL to be rejected")
	}
	remote, _ := url.Parse("http://example.com")
	if _, err := NewLedgerClient(remote, &http.Client{}); err == nil {
		t.Fatal("expected remote URL to be rejected")
	}
	local, _ := url.Parse("http://127.0.0.1:8080")
	if _, err := NewLedgerClient(local, nil); err == nil {
		t.Fatal("expected nil HTTP client to be rejected")
	}
}

func TestLedgerClientRejectsInvalidIDBeforeRequest(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
	}))
	t.Cleanup(server.Close)
	client := newTestLedgerClient(t, server.URL, time.Second)
	if _, err := client.Case(t.Context(), "not-a-uuid"); err == nil {
		t.Fatal("expected invalid ID to be rejected")
	}
	if got := requests.Load(); got != 0 {
		t.Fatalf("invalid ID caused %d requests", got)
	}
}

func newTestLedgerClient(t *testing.T, rawURL string, timeout time.Duration) *LedgerClient {
	t.Helper()
	baseURL, err := url.Parse(rawURL)
	if err != nil {
		t.Fatal(err)
	}
	client, err := NewLedgerClient(baseURL, &http.Client{Timeout: timeout})
	if err != nil {
		t.Fatalf("NewLedgerClient: %v", err)
	}
	return client
}

func ledgerEditable() domain.Editable {
	due := time.Date(2030, 1, 2, 0, 0, 0, 0, time.UTC)
	return domain.Editable{
		Summary:               "Synthetic accelerator repair",
		Description:           "do-not-project",
		Site:                  "example-site-a",
		ContractingProvider:   "example-vendor",
		Assets:                []domain.Asset{{Facility: "example-facility", ChassisSerial: "CHASSIS-EXAMPLE-001"}},
		ExternalRefs:          []domain.ExternalRef{{System: "support", Provider: "example-vendor", TicketID: "ticket-1001"}},
		Owner:                 "example-owner",
		NextAction:            "Arrange repair",
		NextActionOwner:       "example-owner",
		NextActionDueAt:       &due,
		RequestedAction:       "Replace accelerator",
		CompletedAction:       "Accelerator replaced",
		Phase:                 domain.PhaseTriage,
		BlockedOn:             domain.BlockedNone,
		VerificationStatus:    domain.VerificationPending,
		ReturnToServiceStatus: domain.ReturnPending,
	}
}
