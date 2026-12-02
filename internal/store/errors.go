package store

import "errors"

var (
	ErrNotFound            = errors.New("case not found")
	ErrRevisionConflict    = errors.New("case revision conflict")
	ErrIdempotencyConflict = errors.New("idempotency key reused with a different request")
)
