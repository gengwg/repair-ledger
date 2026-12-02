package domain_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"repair-ledger/internal/domain"
)

func validEditable() domain.Editable {
	due := time.Date(2030, 1, 2, 0, 0, 0, 0, time.UTC)
	start := time.Date(2030, 1, 1, 10, 0, 0, 0, time.UTC)
	end := start.Add(2 * time.Hour)
	return domain.Editable{
		Summary:             "Accelerator requires replacement",
		Description:         "Synthetic diagnostic description",
		Site:                "example-site-a",
		ContractingProvider: "example-vendor",
		SiteOperator:        "example-operator",
		Assets: []domain.Asset{{
			Facility:        "example-facility",
			MachineHint:     "example-node-001",
			ProviderAssetID: "asset-1001",
			ChassisSerial:   "CHASSIS-EXAMPLE-001",
			SystemUUID:      "00000000-0000-4000-8000-000000000001",
			Components: []domain.Component{{
				Kind:              "accelerator",
				Slot:              "0",
				PCIAddress:        "0000:01:00.0",
				Serial:            "GPU-EXAMPLE-001",
				UUID:              "10000000-0000-4000-8000-000000000001",
				ReplacementSerial: "GPU-EXAMPLE-901",
				ReplacementUUID:   "10000000-0000-4000-8000-000000000901",
			}},
		}},
		ExternalRefs: []domain.ExternalRef{{
			System:    "support-portal",
			Provider:  "example-vendor",
			TicketID:  "ticket-1001",
			URL:       "https://tickets.example/cases/1001",
			Role:      "support",
			RawStatus: "waiting for parts",
		}},
		Owner:                 "example-owner",
		NextAction:            "Confirm the maintenance window",
		NextActionOwner:       "example-coordinator",
		NextActionDueAt:       &due,
		RequestedAction:       "Replace the accelerator",
		CompletedAction:       "",
		MaintenanceStart:      &start,
		MaintenanceEnd:        &end,
		Phase:                 domain.PhaseTriage,
		BlockedOn:             domain.BlockedNone,
		VerificationStatus:    domain.VerificationPending,
		VerificationSummary:   "",
		ReturnToServiceStatus: domain.ReturnPending,
	}
}

func validCase(phase domain.Phase) domain.Case {
	editable := validEditable()
	editable.Phase = phase
	return domain.Case{
		ID:        "case-1",
		Editable:  editable,
		Revision:  3,
		CreatedAt: time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC),
		UpdatedAt: time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC),
	}
}

func TestValidateCreateAcceptsSyntheticAcceleratorCase(t *testing.T) {
	if err := domain.ValidateCreate(validEditable()); err != nil {
		t.Fatalf("valid case rejected: %v", err)
	}
}

func TestValidateCreateRejectsMissingRequiredFields(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*domain.Editable)
	}{
		{"summary", func(in *domain.Editable) { in.Summary = " " }},
		{"site", func(in *domain.Editable) { in.Site = "" }},
		{"provider", func(in *domain.Editable) { in.ContractingProvider = "" }},
		{"owner", func(in *domain.Editable) { in.Owner = "" }},
		{"assets", func(in *domain.Editable) { in.Assets = nil }},
		{"asset facility", func(in *domain.Editable) { in.Assets[0].Facility = "" }},
		{"asset durable identity", func(in *domain.Editable) {
			in.Assets[0].ProviderAssetID = ""
			in.Assets[0].ChassisSerial = ""
			in.Assets[0].SystemUUID = ""
		}},
		{"component kind", func(in *domain.Editable) { in.Assets[0].Components[0].Kind = "" }},
		{"component identity", func(in *domain.Editable) {
			in.Assets[0].Components[0].Serial = ""
			in.Assets[0].Components[0].UUID = ""
		}},
		{"reference system", func(in *domain.Editable) { in.ExternalRefs[0].System = "" }},
		{"reference provider", func(in *domain.Editable) { in.ExternalRefs[0].Provider = "" }},
		{"reference ticket", func(in *domain.Editable) { in.ExternalRefs[0].TicketID = "" }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			input := validEditable()
			tt.mutate(&input)
			if err := domain.ValidateCreate(input); !errors.Is(err, domain.ErrValidation) {
				t.Fatalf("got %v, want ErrValidation", err)
			}
		})
	}
}

func TestValidateCreateRejectsInvalidEnumsAndInitialState(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*domain.Editable)
	}{
		{"phase", func(in *domain.Editable) { in.Phase = "unknown" }},
		{"non-triage create", func(in *domain.Editable) { in.Phase = domain.PhaseClosed }},
		{"blocked party", func(in *domain.Editable) { in.BlockedOn = "unknown" }},
		{"verification", func(in *domain.Editable) { in.VerificationStatus = "unknown" }},
		{"passed at create", func(in *domain.Editable) { in.VerificationStatus = domain.VerificationPassed }},
		{"return state", func(in *domain.Editable) { in.ReturnToServiceStatus = "unknown" }},
		{"approved at create", func(in *domain.Editable) { in.ReturnToServiceStatus = domain.ReturnApproved }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			input := validEditable()
			tt.mutate(&input)
			if err := domain.ValidateCreate(input); !errors.Is(err, domain.ErrValidation) {
				t.Fatalf("got %v, want ErrValidation", err)
			}
		})
	}
}

func TestValidateCreateRejectsUnsafeExternalURL(t *testing.T) {
	urls := []string{
		"http://tickets.example/cases/1001",
		"https://user@tickets.example/cases/1001",
		"https://tickets.example/cases/1001?token=secret",
		"https://tickets.example/cases/1001#private",
		"https://tickets.example/cases/1001#",
		"https:///cases/1001",
		"javascript:alert(1)",
	}
	for _, value := range urls {
		t.Run(value, func(t *testing.T) {
			input := validEditable()
			input.ExternalRefs[0].URL = value
			if err := domain.ValidateCreate(input); !errors.Is(err, domain.ErrValidation) {
				t.Fatalf("URL %q: got %v, want ErrValidation", value, err)
			}
		})
	}
}

func TestValidateCreateAllowsEncodedFragmentMarker(t *testing.T) {
	input := validEditable()
	input.ExternalRefs[0].URL = "https://tickets.example/cases/1001%23notes"
	if err := domain.ValidateCreate(input); err != nil {
		t.Fatalf("encoded fragment marker rejected: %v", err)
	}
}

func TestValidateCreateRejectsDuplicateTicketTuple(t *testing.T) {
	input := validEditable()
	input.ExternalRefs = append(input.ExternalRefs, domain.ExternalRef{
		System: " support-portal ", Provider: "example-vendor", TicketID: "ticket-1001",
	})
	if err := domain.ValidateCreate(input); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("got %v, want duplicate reference validation", err)
	}
}

func TestValidateCreateRejectsInvalidTimes(t *testing.T) {
	input := validEditable()
	later := input.MaintenanceEnd.Add(time.Second)
	earlier := input.MaintenanceStart.Add(-time.Second)
	input.MaintenanceStart = &later
	input.MaintenanceEnd = &earlier
	if err := domain.ValidateCreate(input); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("got %v, want maintenance interval validation", err)
	}
}

func TestValidationDoesNotMutateInput(t *testing.T) {
	input := validEditable()
	input.Summary = "  Accelerator requires replacement  "
	if err := domain.ValidateCreate(input); err != nil {
		t.Fatal(err)
	}
	if input.Summary != "  Accelerator requires replacement  " {
		t.Fatalf("validation mutated summary to %q", input.Summary)
	}
	if !strings.HasPrefix(input.ExternalRefs[0].System, "support") {
		t.Fatal("unexpected fixture mutation")
	}
}
