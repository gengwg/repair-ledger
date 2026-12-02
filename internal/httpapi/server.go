package httpapi

import (
	"net/http"
	"strings"
	"time"

	"repair-ledger/internal/store"
)

type Server struct {
	store  *store.Store
	assets http.Handler
	now    func() time.Time
}

func New(database *store.Store, assets http.Handler, now func() time.Time) http.Handler {
	if assets == nil {
		assets = http.NotFoundHandler()
	}
	if now == nil {
		now = time.Now
	}
	server := &Server{store: database, assets: assets, now: now}
	return withSecurityHeaders(server)
}

func SetSecurityHeaders(w http.ResponseWriter) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; font-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
}

func withSecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		SetSecurityHeaders(w)
		next.ServeHTTP(w, r)
	})
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	if path == "/v1/cases" {
		switch r.Method {
		case http.MethodPost:
			s.createCase(w, r)
		case http.MethodGet:
			s.listCases(w, r)
		default:
			w.Header().Set("Allow", "GET, POST")
			writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
		}
		return
	}
	if strings.HasPrefix(path, "/v1/cases/") {
		s.routeCase(w, r, strings.TrimPrefix(path, "/v1/cases/"))
		return
	}
	if strings.HasPrefix(path, "/v1/") {
		writeError(w, http.StatusNotFound, "not_found", "API route not found")
		return
	}
	s.assets.ServeHTTP(w, r)
}

func (s *Server) routeCase(w http.ResponseWriter, r *http.Request, remainder string) {
	if strings.HasSuffix(remainder, "/related") {
		id := strings.TrimSuffix(remainder, "/related")
		if id == "" || strings.Contains(id, "/") {
			writeError(w, http.StatusNotFound, "not_found", "case not found")
			return
		}
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
			return
		}
		s.createRelated(w, r, id)
		return
	}
	if remainder == "" || strings.Contains(remainder, "/") {
		writeError(w, http.StatusNotFound, "not_found", "case not found")
		return
	}
	switch r.Method {
	case http.MethodGet:
		s.getCase(w, r, remainder)
	case http.MethodPut:
		s.updateCase(w, r, remainder)
	default:
		w.Header().Set("Allow", "GET, PUT")
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
	}
}
