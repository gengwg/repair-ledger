package httpapi

import (
	"net/http"
	"strconv"
	"strings"

	"repair-ledger/internal/domain"
)

func (s *Server) createCase(w http.ResponseWriter, r *http.Request) {
	actor, ok := writeActor(w, r)
	if !ok {
		return
	}
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if key == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "Idempotency-Key is required")
		return
	}
	var input domain.Editable
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "request body must be one valid JSON object within 1 MiB")
		return
	}
	item, replayed, err := s.store.CreateWithReplay(r.Context(), actor, key, input)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	status := http.StatusCreated
	if replayed {
		status = http.StatusOK
	}
	writeJSON(w, status, item)
}

func (s *Server) getCase(w http.ResponseWriter, r *http.Request, id string) {
	item, err := s.store.Get(r.Context(), id)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) updateCase(w http.ResponseWriter, r *http.Request, id string) {
	actor, ok := writeActor(w, r)
	if !ok {
		return
	}
	revisionText := strings.TrimSpace(r.Header.Get("If-Match"))
	revision, err := strconv.ParseInt(revisionText, 10, 64)
	if revisionText == "" || err != nil || revision < 0 {
		writeError(w, http.StatusBadRequest, "invalid_request", "If-Match must contain the non-negative numeric case revision")
		return
	}
	var input domain.Editable
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "request body must be one valid JSON object within 1 MiB")
		return
	}
	item, err := s.store.Update(r.Context(), actor, id, revision, input)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) createRelated(w http.ResponseWriter, r *http.Request, id string) {
	actor, ok := writeActor(w, r)
	if !ok {
		return
	}
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if key == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "Idempotency-Key is required")
		return
	}
	item, replayed, err := s.store.CreateRelatedWithReplay(r.Context(), actor, key, id)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	status := http.StatusCreated
	if replayed {
		status = http.StatusOK
	}
	writeJSON(w, status, item)
}

func writeActor(w http.ResponseWriter, r *http.Request) (string, bool) {
	actor := strings.TrimSpace(r.Header.Get("X-Demo-Actor"))
	if actor == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "X-Demo-Actor is required for demo writes; it is not authentication")
		return "", false
	}
	return actor, true
}
