package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"

	"repair-ledger/internal/domain"
)

func (s *Store) Create(ctx context.Context, actor, key string, input domain.Editable) (domain.Case, error) {
	item, _, err := s.CreateWithReplay(ctx, actor, key, input)
	return item, err
}

func (s *Store) CreateWithReplay(ctx context.Context, actor, key string, input domain.Editable) (domain.Case, bool, error) {
	input, hash, err := prepareCreate(input, key)
	if err != nil {
		return domain.Case{}, false, err
	}
	if strings.TrimSpace(actor) == "" {
		return domain.Case{}, false, fmt.Errorf("%w: synthetic actor is required", domain.ErrValidation)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.Case{}, false, err
	}
	defer tx.Rollback()
	existing, found, err := idempotentCase(ctx, tx, key, hash)
	if err != nil {
		return domain.Case{}, false, err
	}
	if found {
		if err := tx.Commit(); err != nil {
			return domain.Case{}, false, err
		}
		return existing, true, nil
	}
	item, err := insertNewCase(ctx, tx, actor, key, hash, input, "created", "created case")
	if err != nil {
		return domain.Case{}, false, err
	}
	if err := tx.Commit(); err != nil {
		return domain.Case{}, false, err
	}
	return item, false, nil
}

func (s *Store) Get(ctx context.Context, id string) (domain.Case, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return domain.Case{}, err
	}
	defer tx.Rollback()
	item, err := getCaseTx(ctx, tx, id)
	if err != nil {
		return domain.Case{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.Case{}, err
	}
	return item, nil
}

func (s *Store) Update(ctx context.Context, actor, id string, expectedRevision int64, input domain.Editable) (domain.Case, error) {
	if strings.TrimSpace(actor) == "" {
		return domain.Case{}, fmt.Errorf("%w: synthetic actor is required", domain.ErrValidation)
	}
	input = domain.NormalizeEditable(input)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.Case{}, err
	}
	defer tx.Rollback()
	current, err := getCaseTx(ctx, tx, id)
	if err != nil {
		return domain.Case{}, err
	}
	if current.Revision != expectedRevision {
		return domain.Case{}, fmt.Errorf("%w: read revision %d, update revision %d", ErrRevisionConflict, expectedRevision, current.Revision)
	}
	if err := domain.ValidateUpdate(current, input); err != nil {
		return domain.Case{}, err
	}
	if reflect.DeepEqual(current.Editable, input) {
		if err := tx.Commit(); err != nil {
			return domain.Case{}, err
		}
		return current, nil
	}
	previousPhase := current.Phase
	current.Editable = input
	current.Revision++
	current.UpdatedAt = time.Now().UTC()
	if err := updateCaseTx(ctx, tx, current, expectedRevision); err != nil {
		return domain.Case{}, err
	}
	summary := "updated case details"
	if previousPhase != current.Phase {
		summary = fmt.Sprintf("moved phase from %s to %s", previousPhase, current.Phase)
	}
	if err := addEventTx(ctx, tx, current.ID, current.UpdatedAt, actor, "updated", summary); err != nil {
		return domain.Case{}, err
	}
	current, err = getCaseTx(ctx, tx, id)
	if err != nil {
		return domain.Case{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.Case{}, err
	}
	return current, nil
}

func (s *Store) CreateRelated(ctx context.Context, actor, key, sourceID string) (domain.Case, error) {
	item, _, err := s.CreateRelatedWithReplay(ctx, actor, key, sourceID)
	return item, err
}

func (s *Store) CreateRelatedWithReplay(ctx context.Context, actor, key, sourceID string) (domain.Case, bool, error) {
	if strings.TrimSpace(actor) == "" {
		return domain.Case{}, false, fmt.Errorf("%w: synthetic actor is required", domain.ErrValidation)
	}
	if strings.TrimSpace(key) == "" {
		return domain.Case{}, false, fmt.Errorf("%w: idempotency key is required", domain.ErrValidation)
	}
	hash := requestHash("related\x00" + sourceID)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.Case{}, false, err
	}
	defer tx.Rollback()
	existing, found, err := idempotentCase(ctx, tx, key, hash)
	if err != nil {
		return domain.Case{}, false, err
	}
	if found {
		if err := tx.Commit(); err != nil {
			return domain.Case{}, false, err
		}
		return existing, true, nil
	}
	source, err := getCaseTx(ctx, tx, sourceID)
	if err != nil {
		return domain.Case{}, false, err
	}
	input := domain.RelatedEditable(source)
	if err := domain.ValidateCreate(input); err != nil {
		return domain.Case{}, false, err
	}
	item, err := insertNewCase(ctx, tx, actor, key, hash, input, "related_created", "created related case from "+source.ID)
	if err != nil {
		return domain.Case{}, false, err
	}
	targets := append([]string{source.ID}, source.RelatedCaseIDs...)
	for _, target := range targets {
		left, right := item.ID, target
		if right < left {
			left, right = right, left
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO case_links (case_id, related_case_id) VALUES (?, ?)`, left, right); err != nil {
			return domain.Case{}, false, fmt.Errorf("link related case: %w", err)
		}
	}
	item, err = getCaseTx(ctx, tx, item.ID)
	if err != nil {
		return domain.Case{}, false, err
	}
	if err := tx.Commit(); err != nil {
		return domain.Case{}, false, err
	}
	return item, false, nil
}

func prepareCreate(input domain.Editable, key string) (domain.Editable, string, error) {
	if strings.TrimSpace(key) == "" {
		return domain.Editable{}, "", fmt.Errorf("%w: idempotency key is required", domain.ErrValidation)
	}
	input = domain.NormalizeEditable(input)
	if input.Phase == "" {
		input.Phase = domain.PhaseTriage
	}
	if input.BlockedOn == "" {
		input.BlockedOn = domain.BlockedNone
	}
	if input.VerificationStatus == "" {
		input.VerificationStatus = domain.VerificationPending
	}
	if input.ReturnToServiceStatus == "" {
		input.ReturnToServiceStatus = domain.ReturnPending
	}
	if err := domain.ValidateCreate(input); err != nil {
		return domain.Editable{}, "", err
	}
	encoded, err := json.Marshal(input)
	if err != nil {
		return domain.Editable{}, "", err
	}
	return input, requestHash(string(encoded)), nil
}

func requestHash(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func idempotentCase(ctx context.Context, tx *sql.Tx, key, hash string) (domain.Case, bool, error) {
	var storedHash, caseID string
	err := tx.QueryRowContext(ctx, `SELECT request_hash, case_id FROM idempotency WHERE key = ?`, key).Scan(&storedHash, &caseID)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Case{}, false, nil
	}
	if err != nil {
		return domain.Case{}, false, err
	}
	if storedHash != hash {
		return domain.Case{}, false, ErrIdempotencyConflict
	}
	item, err := getCaseTx(ctx, tx, caseID)
	return item, true, err
}

func insertNewCase(ctx context.Context, tx *sql.Tx, actor, key, hash string, input domain.Editable, eventType, eventSummary string) (domain.Case, error) {
	id, err := newUUID()
	if err != nil {
		return domain.Case{}, err
	}
	now := time.Now().UTC()
	item := domain.Case{ID: id, Editable: input, Revision: 1, CreatedAt: now, UpdatedAt: now}
	payload, err := marshalPayload(item)
	if err != nil {
		return domain.Case{}, err
	}
	if err := insertCaseTx(ctx, tx, item, payload); err != nil {
		return domain.Case{}, err
	}
	if err := addEventTx(ctx, tx, id, now, actor, eventType, eventSummary); err != nil {
		return domain.Case{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO idempotency (key, request_hash, case_id) VALUES (?, ?, ?)`, key, hash, id); err != nil {
		return domain.Case{}, fmt.Errorf("save idempotency key: %w", err)
	}
	return getCaseTx(ctx, tx, id)
}

func insertCaseTx(ctx context.Context, tx *sql.Tx, item domain.Case, payload string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO cases (
		id, created_at, updated_at, revision, phase, site, provider, owner, blocked_on, next_action_due_at, payload
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		item.ID, formatTime(item.CreatedAt), formatTime(item.UpdatedAt), item.Revision, item.Phase,
		item.Site, item.ContractingProvider, item.Owner, item.BlockedOn, formatOptionalTime(item.NextActionDueAt), payload)
	return err
}

func updateCaseTx(ctx context.Context, tx *sql.Tx, item domain.Case, expectedRevision int64) error {
	payload, err := marshalPayload(item)
	if err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `UPDATE cases SET
		updated_at = ?, revision = ?, phase = ?, site = ?, provider = ?, owner = ?, blocked_on = ?, next_action_due_at = ?, payload = ?
		WHERE id = ? AND revision = ?`,
		formatTime(item.UpdatedAt), item.Revision, item.Phase, item.Site, item.ContractingProvider,
		item.Owner, item.BlockedOn, formatOptionalTime(item.NextActionDueAt), payload, item.ID, expectedRevision)
	if err != nil {
		return err
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if changed != 1 {
		return ErrRevisionConflict
	}
	return nil
}

func marshalPayload(item domain.Case) (string, error) {
	item.Events = nil
	item.RelatedCaseIDs = nil
	encoded, err := json.Marshal(item)
	return string(encoded), err
}

func getCaseTx(ctx context.Context, tx *sql.Tx, id string) (domain.Case, error) {
	var payload string
	err := tx.QueryRowContext(ctx, `SELECT payload FROM cases WHERE id = ?`, id).Scan(&payload)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Case{}, ErrNotFound
	}
	if err != nil {
		return domain.Case{}, err
	}
	var item domain.Case
	if err := json.Unmarshal([]byte(payload), &item); err != nil {
		return domain.Case{}, fmt.Errorf("decode case %s: %w", id, err)
	}
	item.Events = nil
	item.RelatedCaseIDs = nil
	rows, err := tx.QueryContext(ctx, `SELECT at, actor, type, summary FROM events WHERE case_id = ? ORDER BY id DESC LIMIT 100`, id)
	if err != nil {
		return domain.Case{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var event domain.Event
		var at string
		if err := rows.Scan(&at, &event.Actor, &event.Type, &event.Summary); err != nil {
			return domain.Case{}, err
		}
		event.Time, err = time.Parse(time.RFC3339Nano, at)
		if err != nil {
			return domain.Case{}, err
		}
		item.Events = append(item.Events, event)
	}
	if err := rows.Err(); err != nil {
		return domain.Case{}, err
	}
	relations, err := tx.QueryContext(ctx, `SELECT CASE WHEN case_id = ? THEN related_case_id ELSE case_id END
		FROM case_links WHERE case_id = ? OR related_case_id = ? ORDER BY 1`, id, id, id)
	if err != nil {
		return domain.Case{}, err
	}
	defer relations.Close()
	for relations.Next() {
		var relatedID string
		if err := relations.Scan(&relatedID); err != nil {
			return domain.Case{}, err
		}
		item.RelatedCaseIDs = append(item.RelatedCaseIDs, relatedID)
	}
	return item, relations.Err()
}

func addEventTx(ctx context.Context, tx *sql.Tx, caseID string, at time.Time, actor, eventType, summary string) error {
	if _, err := tx.ExecContext(ctx, `INSERT INTO events (case_id, at, actor, type, summary) VALUES (?, ?, ?, ?, ?)`,
		caseID, formatTime(at), strings.TrimSpace(actor), eventType, summary); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM events WHERE case_id = ? AND id NOT IN (
		SELECT id FROM events WHERE case_id = ? ORDER BY id DESC LIMIT 100
	)`, caseID, caseID)
	return err
}

func formatTime(value time.Time) string {
	return value.UTC().Format(time.RFC3339Nano)
}

func formatOptionalTime(value *time.Time) any {
	if value == nil {
		return nil
	}
	return formatTime(*value)
}

func newUUID() (string, error) {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", err
	}
	value[6] = value[6]&0x0f | 0x40
	value[8] = value[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", value[0:4], value[4:6], value[6:8], value[8:10], value[10:16]), nil
}
