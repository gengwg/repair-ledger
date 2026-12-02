package httpapi

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"repair-ledger/internal/domain"
)

type listResponse struct {
	Cases      []domain.Case             `json:"cases"`
	NextCursor string                    `json:"nextCursor,omitempty"`
	AsOf       time.Time                 `json:"asOf"`
	Warnings   []domain.DuplicateWarning `json:"warnings"`
}

type listCursor struct {
	Version   int       `json:"v"`
	CreatedAt time.Time `json:"createdAt"`
	ID        string    `json:"id"`
	AsOf      time.Time `json:"asOf"`
	Filters   string    `json:"filters"`
}

func (s *Server) listCases(w http.ResponseWriter, r *http.Request) {
	options, limit, err := parseListOptions(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	filterHash := hashFilters(options)
	asOf := s.now().UTC()
	var cursor *listCursor
	if raw := strings.TrimSpace(r.URL.Query().Get("cursor")); raw != "" {
		decoded, err := decodeCursor(raw)
		if err != nil || decoded.Version != 1 || decoded.ID == "" || decoded.CreatedAt.IsZero() || decoded.AsOf.IsZero() || decoded.Filters != filterHash {
			writeError(w, http.StatusBadRequest, "invalid_cursor", "cursor is invalid or belongs to different filters")
			return
		}
		cursor = &decoded
		asOf = decoded.AsOf.UTC()
	}
	cases, warnings, err := s.store.List(r.Context(), options, asOf)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	start := 0
	if cursor != nil {
		for start < len(cases) {
			item := cases[start]
			if item.CreatedAt.After(cursor.CreatedAt) || item.CreatedAt.Equal(cursor.CreatedAt) && item.ID > cursor.ID {
				break
			}
			start++
		}
	}
	end := len(cases)
	if limit < end-start {
		end = start + limit
	}
	page := cases[start:end]
	response := listResponse{Cases: page, AsOf: asOf, Warnings: warnings}
	if end < len(cases) && len(page) > 0 {
		last := page[len(page)-1]
		response.NextCursor = encodeCursor(listCursor{
			Version: 1, CreatedAt: last.CreatedAt, ID: last.ID, AsOf: asOf, Filters: filterHash,
		})
	}
	writeJSON(w, http.StatusOK, response)
}

func parseListOptions(r *http.Request) (domain.ListOptions, int, error) {
	query := r.URL.Query()
	for key := range query {
		if len(query[key]) != 1 {
			return domain.ListOptions{}, 0, &queryError{key + " must appear once"}
		}
	}
	options := domain.ListOptions{
		View: domain.View(strings.TrimSpace(query.Get("view"))), Phase: domain.Phase(strings.TrimSpace(query.Get("phase"))),
		BlockedOn: domain.BlockedOn(strings.TrimSpace(query.Get("blockedOn"))), Site: strings.TrimSpace(query.Get("site")),
		Provider: strings.TrimSpace(query.Get("provider")), Owner: strings.TrimSpace(query.Get("owner")),
	}
	if options.View == "" {
		options.View = domain.ViewActive
	}
	switch options.View {
	case domain.ViewActive, domain.ViewOverdue, domain.ViewClosed, domain.ViewAll:
	default:
		return domain.ListOptions{}, 0, &queryError{"unknown view"}
	}
	if options.Phase != "" {
		switch options.Phase {
		case domain.PhaseTriage, domain.PhaseProviderEngaged, domain.PhaseMaintenanceScheduled,
			domain.PhaseRepairComplete, domain.PhaseVerification, domain.PhaseClosed:
		default:
			return domain.ListOptions{}, 0, &queryError{"unknown phase"}
		}
	}
	if options.BlockedOn != "" {
		switch options.BlockedOn {
		case domain.BlockedNone, domain.BlockedOperator, domain.BlockedCustomer, domain.BlockedProvider, domain.BlockedManufacturer:
		default:
			return domain.ListOptions{}, 0, &queryError{"unknown blockedOn"}
		}
	}
	limit := 20
	if raw := strings.TrimSpace(query.Get("limit")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 {
			return domain.ListOptions{}, 0, &queryError{"limit must be a positive integer"}
		}
		limit = parsed
	}
	if limit > 50 {
		limit = 50
	}
	return options, limit, nil
}

type queryError struct{ message string }

func (e *queryError) Error() string { return e.message }

func hashFilters(options domain.ListOptions) string {
	encoded, _ := json.Marshal(options)
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}

func encodeCursor(cursor listCursor) string {
	encoded, _ := json.Marshal(cursor)
	return base64.RawURLEncoding.EncodeToString(encoded)
}

func decodeCursor(raw string) (listCursor, error) {
	encoded, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return listCursor{}, err
	}
	var cursor listCursor
	decoder := json.NewDecoder(strings.NewReader(string(encoded)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&cursor); err != nil {
		return listCursor{}, err
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return listCursor{}, &queryError{"cursor contains trailing JSON"}
	}
	return cursor, nil
}
