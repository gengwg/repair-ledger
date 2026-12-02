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

type preparedSeed struct {
	key     string
	initial domain.Editable
	target  domain.Editable
	phases  []domain.Phase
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
	prepared, err := prepareSeeds(records)
	if err != nil {
		return err
	}
	for _, record := range prepared {
		current, err := db.Create(ctx, "synthetic-seed", record.key, record.initial)
		if err != nil {
			return fmt.Errorf("seed %s create: %w", record.key, err)
		}
		for _, phase := range record.phases {
			next := current.Editable
			next.Phase = phase
			if phase == record.target.Phase {
				next = record.target
			}
			current, err = db.Update(ctx, "synthetic-seed", current.ID, current.Revision, next)
			if err != nil {
				return fmt.Errorf("seed %s advance to %s: %w", record.key, phase, err)
			}
		}
	}
	return nil
}

func prepareSeeds(records []seedRecord) ([]preparedSeed, error) {
	prepared := make([]preparedSeed, 0, len(records))
	keys := make(map[string]struct{}, len(records))
	for index, record := range records {
		if record.Key == "" {
			return nil, fmt.Errorf("seed record %d: key is required", index)
		}
		if _, exists := keys[record.Key]; exists {
			return nil, fmt.Errorf("seed record %d: duplicate key %q", index, record.Key)
		}
		keys[record.Key] = struct{}{}
		target := domain.NormalizeEditable(record.Case)
		phases := phasesThrough(target.Phase)
		if target.Phase != domain.PhaseTriage && len(phases) == 0 {
			return nil, fmt.Errorf("seed record %d: unknown target phase %q", index, target.Phase)
		}
		initial := domain.NormalizeEditable(target)
		initial.Phase = domain.PhaseTriage
		initial.CompletedAction = ""
		initial.VerificationStatus = domain.VerificationPending
		initial.VerificationSummary = ""
		initial.ReturnToServiceStatus = domain.ReturnPending
		if err := domain.ValidateCreate(initial); err != nil {
			return nil, fmt.Errorf("seed record %d create: %w", index, err)
		}
		current := initial
		for _, phase := range phases {
			next := current
			next.Phase = phase
			if phase == target.Phase {
				next = target
			}
			if err := domain.ValidateUpdate(domain.Case{Editable: current}, next); err != nil {
				return nil, fmt.Errorf("seed record %d advance to %s: %w", index, phase, err)
			}
			current = next
		}
		prepared = append(prepared, preparedSeed{key: record.Key, initial: initial, target: target, phases: phases})
	}
	return prepared, nil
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
