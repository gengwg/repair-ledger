package domain_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"repair-ledger/internal/domain"
)

func TestValidateUpdateFollowsLifecycle(t *testing.T) {
	phases := []domain.Phase{
		domain.PhaseTriage,
		domain.PhaseProviderEngaged,
		domain.PhaseMaintenanceScheduled,
		domain.PhaseRepairComplete,
		domain.PhaseVerification,
		domain.PhaseClosed,
	}
	for i := 0; i < len(phases)-1; i++ {
		phase := phases[i]
		t.Run(string(phase), func(t *testing.T) {
			current := validCase(phase)
			next := current.Editable
			next.Phase = phases[i+1]
			if next.Phase == domain.PhaseClosed {
				next.VerificationStatus = domain.VerificationPassed
				next.VerificationSummary = "Synthetic burn-in and fabric checks passed"
				next.ReturnToServiceStatus = domain.ReturnApproved
			}
			if err := domain.ValidateUpdate(current, next); err != nil {
				t.Fatalf("valid transition rejected: %v", err)
			}
		})
	}
}

func TestValidateUpdateRejectsSkippedAndBackwardTransitions(t *testing.T) {
	for _, target := range []domain.Phase{domain.PhaseMaintenanceScheduled, domain.PhaseClosed} {
		current := validCase(domain.PhaseTriage)
		next := current.Editable
		next.Phase = target
		if err := domain.ValidateUpdate(current, next); !errors.Is(err, domain.ErrTransition) {
			t.Fatalf("triage to %s: got %v, want ErrTransition", target, err)
		}
	}
	current := validCase(domain.PhaseVerification)
	next := current.Editable
	next.Phase = domain.PhaseRepairComplete
	if err := domain.ValidateUpdate(current, next); !errors.Is(err, domain.ErrTransition) {
		t.Fatalf("backward transition: got %v, want ErrTransition", err)
	}
}

func TestValidateUpdateRequiresIndependentVerification(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*domain.Editable)
	}{
		{"pending verification", func(in *domain.Editable) {
			in.VerificationStatus = domain.VerificationPending
			in.VerificationSummary = "Not run"
			in.ReturnToServiceStatus = domain.ReturnApproved
		}},
		{"failed verification", func(in *domain.Editable) {
			in.VerificationStatus = domain.VerificationFailed
			in.VerificationSummary = "Synthetic test failed"
			in.ReturnToServiceStatus = domain.ReturnApproved
		}},
		{"missing summary", func(in *domain.Editable) {
			in.VerificationStatus = domain.VerificationPassed
			in.VerificationSummary = " "
			in.ReturnToServiceStatus = domain.ReturnApproved
		}},
		{"pending return", func(in *domain.Editable) {
			in.VerificationStatus = domain.VerificationPassed
			in.VerificationSummary = "Synthetic checks passed"
			in.ReturnToServiceStatus = domain.ReturnPending
		}},
		{"rejected return", func(in *domain.Editable) {
			in.VerificationStatus = domain.VerificationPassed
			in.VerificationSummary = "Synthetic checks passed"
			in.ReturnToServiceStatus = domain.ReturnRejected
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			current := validCase(domain.PhaseVerification)
			next := current.Editable
			next.Phase = domain.PhaseClosed
			tt.mutate(&next)
			if err := domain.ValidateUpdate(current, next); !errors.Is(err, domain.ErrVerification) {
				t.Fatalf("got %v, want ErrVerification", err)
			}
		})
	}
}

func TestValidateUpdateAllowsNotApplicableReturn(t *testing.T) {
	current := validCase(domain.PhaseVerification)
	next := current.Editable
	next.Phase = domain.PhaseClosed
	next.VerificationStatus = domain.VerificationPassed
	next.VerificationSummary = "Retired synthetic asset passed verification"
	next.ReturnToServiceStatus = domain.ReturnNotApplicable
	if err := domain.ValidateUpdate(current, next); err != nil {
		t.Fatalf("not-applicable return rejected: %v", err)
	}
}

func TestValidateUpdateClosedCases(t *testing.T) {
	current := validCase(domain.PhaseClosed)
	next := current.Editable
	next.Summary = "Changed after closure"
	if err := domain.ValidateUpdate(current, next); !errors.Is(err, domain.ErrClosed) {
		t.Fatalf("changed closed case: got %v, want ErrClosed", err)
	}
	if err := domain.ValidateUpdate(current, current.Editable); err != nil {
		t.Fatalf("closed no-op rejected: %v", err)
	}
}

func TestValidateUpdateRejectsBareFragmentDelimiter(t *testing.T) {
	current := validCase(domain.PhaseTriage)
	next := domain.NormalizeEditable(current.Editable)
	next.ExternalRefs[0].URL = "https://tickets.example/cases/1001#"
	if err := domain.ValidateUpdate(current, next); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("got %v, want bare fragment validation", err)
	}
}

func TestRelatedEditableResetsWorkWithoutMutatingSource(t *testing.T) {
	source := validCase(domain.PhaseClosed)
	source.ExternalRefs = append(source.ExternalRefs, domain.ExternalRef{
		System: "rma-portal", Provider: "example-manufacturer", TicketID: "rma-1001",
	})
	original := source
	related := domain.RelatedEditable(source)

	if related.Phase != domain.PhaseTriage || related.BlockedOn != domain.BlockedNone {
		t.Fatalf("related state = %s/%s", related.Phase, related.BlockedOn)
	}
	if related.NextActionDueAt != nil || related.MaintenanceStart != nil || related.MaintenanceEnd != nil {
		t.Fatal("related case retained work timestamps")
	}
	if related.RequestedAction != "" || related.CompletedAction != "" || related.VerificationSummary != "" {
		t.Fatal("related case retained work or verification text")
	}
	if related.VerificationStatus != domain.VerificationPending || related.ReturnToServiceStatus != domain.ReturnPending {
		t.Fatal("related case retained verification decisions")
	}
	if related.Assets[0].Components[0].ReplacementSerial != "" || related.Assets[0].Components[0].ReplacementUUID != "" {
		t.Fatal("related case retained replacement identities")
	}
	if related.Assets[0].ChassisSerial != source.Assets[0].ChassisSerial || !reflect.DeepEqual(related.ExternalRefs, source.ExternalRefs) {
		t.Fatal("related case did not preserve durable identity and external links")
	}
	related.Assets[0].Components[0].Serial = "MUTATED-COPY"
	related.ExternalRefs[0].RawStatus = "MUTATED-COPY"
	if !reflect.DeepEqual(source, original) {
		t.Fatal("editing related case mutated its source")
	}
}

func TestNoOpComparisonUsesNormalizedText(t *testing.T) {
	current := validCase(domain.PhaseTriage)
	next := current.Editable
	next.Summary = "  " + current.Summary + "  "
	if err := domain.ValidateUpdate(current, next); err != nil {
		t.Fatalf("normalized no-op rejected: %v", err)
	}
}

func TestDueTimesUsePointers(t *testing.T) {
	input := validEditable()
	input.NextActionDueAt = nil
	if input.NextActionDueAt != (*time.Time)(nil) {
		t.Fatal("due time must be optional")
	}
}
