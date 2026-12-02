package httpapi_test

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"reflect"
	"sort"
	"strconv"
	"testing"
	"time"

	"repair-ledger/internal/domain"
)

type listResponse struct {
	Cases      []domain.Case             `json:"cases"`
	NextCursor string                    `json:"nextCursor"`
	AsOf       time.Time                 `json:"asOf"`
	Warnings   []domain.DuplicateWarning `json:"warnings"`
}

func getList(t *testing.T, handler http.Handler, query string) listResponse {
	t.Helper()
	rr := apiRequest(t, handler, http.MethodGet, "/v1/cases?"+query, nil, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("list %q: %d %s", query, rr.Code, rr.Body.String())
	}
	var response listResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	return response
}

func TestCursorPaginationStableAcrossUpdatesAndFilterBound(t *testing.T) {
	handler, _ := newAPI(t)
	created := []domain.Case{
		createAPI(t, handler, "one", apiEditable()),
		createAPI(t, handler, "two", apiEditable()),
		createAPI(t, handler, "three", apiEditable()),
	}
	wantOrder := append([]domain.Case(nil), created...)
	sort.Slice(wantOrder, func(i, j int) bool {
		if wantOrder[i].CreatedAt.Equal(wantOrder[j].CreatedAt) {
			return wantOrder[i].ID < wantOrder[j].ID
		}
		return wantOrder[i].CreatedAt.Before(wantOrder[j].CreatedAt)
	})

	first := getList(t, handler, "view=all&limit=1")
	if len(first.Cases) != 1 || first.NextCursor == "" || !first.AsOf.Equal(apiNow) {
		t.Fatalf("first page: %#v", first)
	}
	if len(first.Warnings) != 1 || len(first.Warnings[0].CaseIDs) != 3 {
		t.Fatalf("duplicate warning missing: %#v", first.Warnings)
	}
	var gotIDs []string
	gotIDs = append(gotIDs, first.Cases[0].ID)

	edited := first.Cases[0]
	edited.Summary = "Updated between pages"
	edited = updateAPI(t, handler, edited)
	if edited.Revision != 2 {
		t.Fatal("update between pages failed")
	}

	second := getList(t, handler, "view=all&limit=1&cursor="+first.NextCursor)
	if len(second.Cases) != 1 || second.NextCursor == "" || !second.AsOf.Equal(apiNow) {
		t.Fatalf("second page: %#v", second)
	}
	gotIDs = append(gotIDs, second.Cases[0].ID)
	third := getList(t, handler, "view=all&limit=1&cursor="+second.NextCursor)
	if len(third.Cases) != 1 || third.NextCursor != "" {
		t.Fatalf("third page: %#v", third)
	}
	gotIDs = append(gotIDs, third.Cases[0].ID)
	wantIDs := []string{wantOrder[0].ID, wantOrder[1].ID, wantOrder[2].ID}
	if !reflect.DeepEqual(gotIDs, wantIDs) {
		t.Fatalf("page IDs=%#v, want %#v", gotIDs, wantIDs)
	}

	changedFilter := apiRequest(t, handler, http.MethodGet, "/v1/cases?view=all&owner=someone-else&cursor="+first.NextCursor, nil, nil)
	if changedFilter.Code != http.StatusBadRequest || errorCode(t, changedFilter) != "invalid_cursor" {
		t.Fatalf("changed filter cursor: %d %s", changedFilter.Code, changedFilter.Body.String())
	}
}

func TestListFiltersLimitsAndOverdueUseServerTime(t *testing.T) {
	handler, _ := newAPI(t)
	createAPI(t, handler, "one", apiEditable())
	other := apiEditable()
	other.Owner = "other-owner"
	other.NextActionDueAt = nil
	createAPI(t, handler, "two", other)

	overdue := getList(t, handler, "view=overdue")
	if len(overdue.Cases) != 1 || overdue.Cases[0].Owner != "example-owner" {
		t.Fatalf("overdue cases: %#v", overdue.Cases)
	}
	filtered := getList(t, handler, "view=all&owner=other-owner&phase=triage&blockedOn=none&site=example-site-a&provider=example-vendor")
	if len(filtered.Cases) != 1 || filtered.Cases[0].Owner != "other-owner" {
		t.Fatalf("filtered cases: %#v", filtered.Cases)
	}
	limited := getList(t, handler, "view=all&limit=500")
	if len(limited.Cases) != 2 {
		t.Fatalf("capped limit returned %d cases", len(limited.Cases))
	}
	for _, query := range []string{"limit=nope", "limit=0", "phase=unknown", "view=unknown", "blockedOn=unknown", "cursor=not-valid"} {
		rr := apiRequest(t, handler, http.MethodGet, "/v1/cases?"+query, nil, nil)
		if rr.Code != http.StatusBadRequest {
			t.Fatalf("query %q: status=%d body=%s", query, rr.Code, rr.Body.String())
		}
		assertErrorShape(t, rr)
	}
}

func TestCursorRejectsTrailingJSONAndZeroCreatedAt(t *testing.T) {
	handler, _ := newAPI(t)
	createAPI(t, handler, "one", apiEditable())
	createAPI(t, handler, "two", apiEditable())
	first := getList(t, handler, "view=all&limit=1")
	raw, err := base64.RawURLEncoding.DecodeString(first.NextCursor)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	fields["createdAt"] = "0001-01-01T00:00:00Z"
	zeroCreatedAt, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	for name, cursor := range map[string]string{
		"trailing JSON":   base64.RawURLEncoding.EncodeToString(append(raw, '{', '}')),
		"zero created at": base64.RawURLEncoding.EncodeToString(zeroCreatedAt),
	} {
		t.Run(name, func(t *testing.T) {
			rr := apiRequest(t, handler, http.MethodGet, "/v1/cases?view=all&cursor="+cursor, nil, nil)
			if rr.Code != http.StatusBadRequest || errorCode(t, rr) != "invalid_cursor" {
				t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
			}
		})
	}
}

func TestCursorUsesOpaqueBase64JSON(t *testing.T) {
	handler, _ := newAPI(t)
	createAPI(t, handler, "one", apiEditable())
	createAPI(t, handler, "two", apiEditable())
	response := getList(t, handler, "limit=1")
	if response.NextCursor == "" {
		t.Fatal("missing cursor")
	}
	if _, err := json.Marshal(response.NextCursor); err != nil {
		t.Fatal(err)
	}
	if _, err := strconv.Atoi(response.NextCursor); err == nil {
		t.Fatal("cursor exposed a plain numeric offset")
	}
}
