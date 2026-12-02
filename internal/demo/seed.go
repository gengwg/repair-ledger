package demo

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"time"

	"repair-ledger/internal/domain"
	"repair-ledger/internal/store"
)

type seedRecord struct {
	Key  string          `json:"key"`
	Case domain.Editable `json:"case"`
}

func Seed(ctx context.Context, db *store.Store, input io.Reader) error {
	existing, _, err := db.List(ctx, domain.ListOptions{View: domain.ViewAll}, time.Now())
	if err != nil {
		return fmt.Errorf("check existing cases: %w", err)
	}
	if len(existing) > 0 {
		return nil
	}
	var records []seedRecord
	decoder := json.NewDecoder(io.LimitReader(input, 4<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&records); err != nil {
		return fmt.Errorf("decode synthetic seed: %w", err)
	}
	for index, record := range records {
		if record.Key == "" {
			return fmt.Errorf("seed record %d: key is required", index)
		}
		target := domain.NormalizeEditable(record.Case)
		phases := phasesThrough(target.Phase)
		if target.Phase != domain.PhaseTriage && len(phases) == 0 {
			return fmt.Errorf("seed record %d: unknown target phase %q", index, target.Phase)
		}
		initial := domain.NormalizeEditable(target)
		initial.Phase = domain.PhaseTriage
		initial.CompletedAction = ""
		initial.VerificationStatus = domain.VerificationPending
		initial.VerificationSummary = ""
		initial.ReturnToServiceStatus = domain.ReturnPending
		current, err := db.Create(ctx, "synthetic-seed", record.Key, initial)
		if err != nil {
			return fmt.Errorf("seed record %d create: %w", index, err)
		}
		for _, phase := range phases {
			next := current.Editable
			next.Phase = phase
			if phase == target.Phase {
				next = target
			}
			current, err = db.Update(ctx, "synthetic-seed", current.ID, current.Revision, next)
			if err != nil {
				return fmt.Errorf("seed record %d advance to %s: %w", index, phase, err)
			}
		}
	}
	return nil
}

func phasesThrough(target domain.Phase) []domain.Phase {
	ordered := []domain.Phase{
		domain.PhaseProviderEngaged,
		domain.PhaseMaintenanceScheduled,
		domain.PhaseRepairComplete,
		domain.PhaseVerification,
		domain.PhaseClosed,
	}
	for index, phase := range ordered {
		if phase == target {
			return ordered[:index+1]
		}
	}
	return nil
}
