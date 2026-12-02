package httpapi_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"repair-ledger/internal/domain"
	"repair-ledger/internal/httpapi"
	"repair-ledger/internal/store"
)

var apiNow = time.Date(2030, 1, 3, 0, 0, 0, 0, time.UTC)

func newAPI(t *testing.T) (http.Handler, *store.Store) {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return httpapi.New(db, nil, func() time.Time { return apiNow }), db
}

func apiEditable() domain.Editable {
	due := time.Date(2030, 1, 2, 0, 0, 0, 0, time.UTC)
	return domain.Editable{
		Summary: "Synthetic accelerator repair", Description: "Browser-safe <text>", Site: "example-site-a",
		ContractingProvider: "example-vendor", SiteOperator: "example-operator",
		Assets:       []domain.Asset{{Facility: "example-facility", ChassisSerial: "CHASSIS-EXAMPLE-001"}},
		ExternalRefs: []domain.ExternalRef{{System: "support-portal", Provider: "example-vendor", TicketID: "ticket-1001", URL: "https://tickets.example/cases/1001"}},
		Owner:        "example-owner", NextAction: "Arrange repair", NextActionOwner: "example-owner", NextActionDueAt: &due,
		Phase: domain.PhaseTriage, BlockedOn: domain.BlockedNone,
		VerificationStatus: domain.VerificationPending, ReturnToServiceStatus: domain.ReturnPending,
	}
}

func apiRequest(t *testing.T, handler http.Handler, method, path string, body any, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var reader *bytes.Reader
	if body == nil {
		reader = bytes.NewReader(nil)
	} else if raw, ok := body.(string); ok {
		reader = bytes.NewReader([]byte(raw))
	} else {
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(encoded)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	return rr
}

func createAPI(t *testing.T, handler http.Handler, key string, input domain.Editable) domain.Case {
	t.Helper()
	rr := apiRequest(t, handler, http.MethodPost, "/v1/cases", input, map[string]string{
		"X-Demo-Actor": "test-actor", "Idempotency-Key": key,
	})
	if rr.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rr.Code, rr.Body.String())
	}
	var created domain.Case
	if err := json.Unmarshal(rr.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	return created
}

func updateAPI(t *testing.T, handler http.Handler, item domain.Case) domain.Case {
	t.Helper()
	rr := apiRequest(t, handler, http.MethodPut, "/v1/cases/"+item.ID, item.Editable, map[string]string{
		"X-Demo-Actor": "test-actor", "If-Match": strconv.FormatInt(item.Revision, 10),
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("update: %d %s", rr.Code, rr.Body.String())
	}
	var updated domain.Case
	if err := json.Unmarshal(rr.Body.Bytes(), &updated); err != nil {
		t.Fatal(err)
	}
	return updated
}

func closeAPI(t *testing.T, handler http.Handler, item domain.Case) domain.Case {
	t.Helper()
	for _, phase := range []domain.Phase{
		domain.PhaseProviderEngaged, domain.PhaseMaintenanceScheduled, domain.PhaseRepairComplete,
		domain.PhaseVerification, domain.PhaseClosed,
	} {
		item.Phase = phase
		if phase == domain.PhaseClosed {
			item.VerificationStatus = domain.VerificationPassed
			item.VerificationSummary = "Synthetic independent checks passed"
			item.ReturnToServiceStatus = domain.ReturnApproved
		}
		item = updateAPI(t, handler, item)
	}
	return item
}

func TestCreateRequiresStrictJSONAndSyntheticWriteHeaders(t *testing.T) {
	handler, _ := newAPI(t)
	input := apiEditable()
	for _, tt := range []struct {
		name, actor, key, body string
	}{
		{"missing actor", "", "key", mustJSON(t, input)},
		{"missing key", "actor", "", mustJSON(t, input)},
		{"unknown field", "actor", "key", `{"summary":"x","unknown":true}`},
		{"trailing value", "actor", "key", mustJSON(t, input) + `{}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rr := apiRequest(t, handler, http.MethodPost, "/v1/cases", tt.body, map[string]string{
				"X-Demo-Actor": tt.actor, "Idempotency-Key": tt.key,
			})
			if rr.Code != http.StatusBadRequest {
				t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
			}
			assertErrorShape(t, rr)
		})
	}
}

func TestCreateReplayAndIdempotencyConflict(t *testing.T) {
	handler, _ := newAPI(t)
	input := apiEditable()
	created := createAPI(t, handler, "same-key", input)
	if len(created.Events) != 1 || created.Description != "Browser-safe <text>" {
		t.Fatalf("unexpected created case: %#v", created)
	}
	replay := apiRequest(t, handler, http.MethodPost, "/v1/cases", input, map[string]string{
		"X-Demo-Actor": "test-actor", "Idempotency-Key": "same-key",
	})
	if replay.Code != http.StatusOK {
		t.Fatalf("replay status=%d body=%s", replay.Code, replay.Body.String())
	}
	var replayed domain.Case
	if err := json.Unmarshal(replay.Body.Bytes(), &replayed); err != nil {
		t.Fatal(err)
	}
	if replayed.ID != created.ID || len(replayed.Events) != 1 {
		t.Fatalf("replay duplicated work: %#v", replayed)
	}
	input.Summary = "Changed request"
	conflict := apiRequest(t, handler, http.MethodPost, "/v1/cases", input, map[string]string{
		"X-Demo-Actor": "test-actor", "Idempotency-Key": "same-key",
	})
	if conflict.Code != http.StatusConflict {
		t.Fatalf("conflict status=%d", conflict.Code)
	}
	if got := errorCode(t, conflict); got != "idempotency_conflict" {
		t.Fatalf("code=%q", got)
	}
	if conflict.Header().Get("X-Content-Type-Options") != "nosniff" || !strings.Contains(conflict.Header().Get("Content-Security-Policy"), "default-src 'self'") {
		t.Fatal("missing security headers")
	}
}

func TestUpdateRequiresCurrentRevision(t *testing.T) {
	handler, _ := newAPI(t)
	created := createAPI(t, handler, "create", apiEditable())
	for _, value := range []string{"", "not-a-number", "0"} {
		rr := apiRequest(t, handler, http.MethodPut, "/v1/cases/"+created.ID, created.Editable, map[string]string{
			"X-Demo-Actor": "test-actor", "If-Match": value,
		})
		want := http.StatusBadRequest
		if value == "0" {
			want = http.StatusConflict
		}
		if rr.Code != want {
			t.Fatalf("If-Match %q: status=%d want=%d body=%s", value, rr.Code, want, rr.Body.String())
		}
		assertErrorShape(t, rr)
	}
	next := created.Editable
	next.Summary = "Updated through API"
	updated := updateAPI(t, handler, domain.Case{ID: created.ID, Editable: next, Revision: 1})
	if updated.Revision != 2 || updated.Summary != next.Summary {
		t.Fatalf("unexpected update: %#v", updated)
	}
}

func TestClosedCaseAndRelatedEndpoint(t *testing.T) {
	handler, _ := newAPI(t)
	created := createAPI(t, handler, "create", apiEditable())
	closed := closeAPI(t, handler, created)
	closed.Summary = "Rewrite closed history"
	rr := apiRequest(t, handler, http.MethodPut, "/v1/cases/"+closed.ID, closed.Editable, map[string]string{
		"X-Demo-Actor": "test-actor", "If-Match": strconv.FormatInt(closed.Revision, 10),
	})
	if rr.Code != http.StatusConflict || errorCode(t, rr) != "closed_case" {
		t.Fatalf("closed update: %d %s", rr.Code, rr.Body.String())
	}
	related := apiRequest(t, handler, http.MethodPost, "/v1/cases/"+closed.ID+"/related", nil, map[string]string{
		"X-Demo-Actor": "test-actor", "Idempotency-Key": "related-1",
	})
	if related.Code != http.StatusCreated {
		t.Fatalf("related: %d %s", related.Code, related.Body.String())
	}
	var relatedCase domain.Case
	if err := json.Unmarshal(related.Body.Bytes(), &relatedCase); err != nil {
		t.Fatal(err)
	}
	if relatedCase.Phase != domain.PhaseTriage || len(relatedCase.RelatedCaseIDs) != 1 || relatedCase.RelatedCaseIDs[0] != closed.ID {
		t.Fatalf("unexpected related case: %#v", relatedCase)
	}
	replay := apiRequest(t, handler, http.MethodPost, "/v1/cases/"+closed.ID+"/related", nil, map[string]string{
		"X-Demo-Actor": "test-actor", "Idempotency-Key": "related-1",
	})
	if replay.Code != http.StatusOK {
		t.Fatalf("related replay: %d %s", replay.Code, replay.Body.String())
	}
	missing := apiRequest(t, handler, http.MethodGet, "/v1/cases/does-not-exist", nil, nil)
	if missing.Code != http.StatusNotFound || errorCode(t, missing) != "not_found" {
		t.Fatalf("missing get: %d %s", missing.Code, missing.Body.String())
	}
}

func TestValidationAndMethodErrorsUseConsistentJSON(t *testing.T) {
	handler, _ := newAPI(t)
	input := apiEditable()
	input.ExternalRefs[0].URL = "http://unsafe.example/ticket"
	invalid := apiRequest(t, handler, http.MethodPost, "/v1/cases", input, map[string]string{
		"X-Demo-Actor": "actor", "Idempotency-Key": "invalid",
	})
	if invalid.Code != http.StatusUnprocessableEntity || errorCode(t, invalid) != "validation_failed" {
		t.Fatalf("validation: %d %s", invalid.Code, invalid.Body.String())
	}
	method := apiRequest(t, handler, http.MethodDelete, "/v1/cases", nil, nil)
	if method.Code != http.StatusMethodNotAllowed {
		t.Fatalf("method status=%d", method.Code)
	}
	assertErrorShape(t, method)
}

func assertErrorShape(t *testing.T, rr *httptest.ResponseRecorder) {
	t.Helper()
	var body map[string]map[string]string
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatalf("error is not JSON: %v %s", err, rr.Body.String())
	}
	if body["error"]["code"] == "" || body["error"]["message"] == "" {
		t.Fatalf("incomplete error: %s", rr.Body.String())
	}
}

func errorCode(t *testing.T, rr *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	return body.Error.Code
}

func mustJSON(t *testing.T, value any) string {
	t.Helper()
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(encoded)
}
