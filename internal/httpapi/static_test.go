package httpapi_test

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"repair-ledger/internal/httpapi"
	"repair-ledger/internal/store"
	"repair-ledger/web"
)

func TestStaticAssetsAndSecurityHeaders(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "static.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	handler := httpapi.New(db, web.Assets(), func() time.Time { return apiNow })

	for _, tt := range []struct {
		path, wantType, contains string
		status                   int
	}{
		{path: "/", status: http.StatusOK, wantType: "text/html", contains: "<title>Repair Ledger</title>"},
		{path: "/app.js", status: http.StatusOK, wantType: "javascript", contains: "loadQueue"},
		{path: "/favicon.svg", status: http.StatusOK, wantType: "image/svg+xml", contains: "<svg"},
		{path: "/missing", status: http.StatusNotFound, wantType: "text/plain"},
	} {
		t.Run(tt.path, func(t *testing.T) {
			rr := apiRequest(t, handler, http.MethodGet, tt.path, nil, nil)
			if rr.Code != tt.status {
				t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
			}
			if got := rr.Header().Get("Content-Type"); !strings.Contains(got, tt.wantType) {
				t.Fatalf("Content-Type=%q, want %q", got, tt.wantType)
			}
			if !strings.Contains(rr.Body.String(), tt.contains) && tt.contains != "" {
				t.Fatalf("response does not contain %q", tt.contains)
			}
			if !strings.Contains(rr.Header().Get("Content-Security-Policy"), "script-src 'self'") {
				t.Fatal("missing restrictive script CSP")
			}
		})
	}
}
