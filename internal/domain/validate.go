package domain

import (
	"errors"
	"fmt"
	"net/url"
	"reflect"
	"strings"
	"time"
)

var (
	ErrValidation   = errors.New("invalid case")
	ErrClosed       = errors.New("closed case is read-only")
	ErrTransition   = errors.New("invalid lifecycle transition")
	ErrVerification = errors.New("closure requires independent verification")
)

func NormalizeEditable(input Editable) Editable {
	next := input
	next.Summary = strings.TrimSpace(next.Summary)
	next.Description = strings.TrimSpace(next.Description)
	next.Site = strings.TrimSpace(next.Site)
	next.ContractingProvider = strings.TrimSpace(next.ContractingProvider)
	next.SiteOperator = strings.TrimSpace(next.SiteOperator)
	next.Owner = strings.TrimSpace(next.Owner)
	next.NextAction = strings.TrimSpace(next.NextAction)
	next.NextActionOwner = strings.TrimSpace(next.NextActionOwner)
	next.RequestedAction = strings.TrimSpace(next.RequestedAction)
	next.CompletedAction = strings.TrimSpace(next.CompletedAction)
	next.VerificationSummary = strings.TrimSpace(next.VerificationSummary)
	next.NextActionDueAt = cloneTime(input.NextActionDueAt)
	next.MaintenanceStart = cloneTime(input.MaintenanceStart)
	next.MaintenanceEnd = cloneTime(input.MaintenanceEnd)

	next.Assets = append([]Asset(nil), input.Assets...)
	for i := range next.Assets {
		next.Assets[i].Facility = strings.TrimSpace(next.Assets[i].Facility)
		next.Assets[i].MachineHint = strings.TrimSpace(next.Assets[i].MachineHint)
		next.Assets[i].ProviderAssetID = strings.TrimSpace(next.Assets[i].ProviderAssetID)
		next.Assets[i].ChassisSerial = strings.TrimSpace(next.Assets[i].ChassisSerial)
		next.Assets[i].SystemUUID = strings.TrimSpace(next.Assets[i].SystemUUID)
		next.Assets[i].Components = append([]Component(nil), input.Assets[i].Components...)
		for j := range next.Assets[i].Components {
			component := &next.Assets[i].Components[j]
			component.Kind = strings.TrimSpace(component.Kind)
			component.Slot = strings.TrimSpace(component.Slot)
			component.PCIAddress = strings.TrimSpace(component.PCIAddress)
			component.Serial = strings.TrimSpace(component.Serial)
			component.UUID = strings.TrimSpace(component.UUID)
			component.ReplacementSerial = strings.TrimSpace(component.ReplacementSerial)
			component.ReplacementUUID = strings.TrimSpace(component.ReplacementUUID)
		}
	}

	next.ExternalRefs = append([]ExternalRef(nil), input.ExternalRefs...)
	for i := range next.ExternalRefs {
		ref := &next.ExternalRefs[i]
		ref.System = strings.TrimSpace(ref.System)
		ref.Provider = strings.TrimSpace(ref.Provider)
		ref.TicketID = strings.TrimSpace(ref.TicketID)
		ref.URL = strings.TrimSpace(ref.URL)
		ref.Role = strings.TrimSpace(ref.Role)
		ref.RawStatus = strings.TrimSpace(ref.RawStatus)
	}
	return next
}

func ValidateCreate(input Editable) error {
	input = NormalizeEditable(input)
	if input.Phase == "" {
		input.Phase = PhaseTriage
	}
	if input.BlockedOn == "" {
		input.BlockedOn = BlockedNone
	}
	if input.VerificationStatus == "" {
		input.VerificationStatus = VerificationPending
	}
	if input.ReturnToServiceStatus == "" {
		input.ReturnToServiceStatus = ReturnPending
	}
	if input.Phase != PhaseTriage {
		return fmt.Errorf("%w: a new case must start in triage", ErrValidation)
	}
	if input.VerificationStatus != VerificationPending || input.ReturnToServiceStatus != ReturnPending {
		return fmt.Errorf("%w: a new case cannot start with verification decisions", ErrValidation)
	}
	return validateEditable(input)
}

func ValidateUpdate(current Case, input Editable) error {
	input = NormalizeEditable(input)
	current.Editable = NormalizeEditable(current.Editable)
	if reflect.DeepEqual(current.Editable, input) {
		return nil
	}
	if current.Phase == PhaseClosed {
		return ErrClosed
	}
	if err := validateEditable(input); err != nil {
		return err
	}
	if input.Phase != current.Phase && nextPhase[current.Phase] != input.Phase {
		return fmt.Errorf("%w: %s to %s", ErrTransition, current.Phase, input.Phase)
	}
	if input.Phase == PhaseClosed {
		if input.VerificationStatus != VerificationPassed {
			return fmt.Errorf("%w: verification must pass", ErrVerification)
		}
		if input.VerificationSummary == "" {
			return fmt.Errorf("%w: verification summary is required", ErrVerification)
		}
		if input.ReturnToServiceStatus != ReturnApproved && input.ReturnToServiceStatus != ReturnNotApplicable {
			return fmt.Errorf("%w: return to service must be approved or not applicable", ErrVerification)
		}
	}
	return nil
}

func validateEditable(input Editable) error {
	if input.Summary == "" || input.Site == "" || input.ContractingProvider == "" || input.Owner == "" {
		return fmt.Errorf("%w: summary, site, contractingProvider and owner are required", ErrValidation)
	}
	if !knownPhase(input.Phase) || !knownBlockedOn(input.BlockedOn) ||
		!knownVerification(input.VerificationStatus) || !knownReturn(input.ReturnToServiceStatus) {
		return fmt.Errorf("%w: unknown lifecycle state", ErrValidation)
	}
	if len(input.Assets) == 0 {
		return fmt.Errorf("%w: at least one asset is required", ErrValidation)
	}
	for i, asset := range input.Assets {
		if asset.Facility == "" {
			return fmt.Errorf("%w: asset %d facility is required", ErrValidation, i)
		}
		if asset.ProviderAssetID == "" && asset.ChassisSerial == "" && asset.SystemUUID == "" {
			return fmt.Errorf("%w: asset %d needs a durable identity", ErrValidation, i)
		}
		for j, component := range asset.Components {
			if component.Kind == "" || (component.Serial == "" && component.UUID == "") {
				return fmt.Errorf("%w: component %d.%d needs a kind and serial or UUID", ErrValidation, i, j)
			}
		}
	}
	seen := make(map[string]struct{}, len(input.ExternalRefs))
	for i, ref := range input.ExternalRefs {
		if ref.System == "" || ref.Provider == "" || ref.TicketID == "" {
			return fmt.Errorf("%w: external reference %d needs system, provider and ticketId", ErrValidation, i)
		}
		key := ticketKey(ref)
		if _, exists := seen[key]; exists {
			return fmt.Errorf("%w: duplicate external reference %q", ErrValidation, ref.TicketID)
		}
		seen[key] = struct{}{}
		if ref.URL != "" {
			parsed, err := url.Parse(ref.URL)
			if err != nil || parsed.Scheme != "https" || parsed.Hostname() == "" || parsed.User != nil ||
				parsed.RawQuery != "" || parsed.ForceQuery || strings.Contains(ref.URL, "#") || parsed.Opaque != "" {
				return fmt.Errorf("%w: external reference %d URL must be HTTPS without credentials, query or fragment", ErrValidation, i)
			}
		}
	}
	if input.MaintenanceStart != nil && input.MaintenanceEnd != nil && !input.MaintenanceEnd.After(*input.MaintenanceStart) {
		return fmt.Errorf("%w: maintenance end must be after start", ErrValidation)
	}
	return nil
}

func knownPhase(value Phase) bool {
	_, ok := nextPhase[value]
	return ok || value == PhaseClosed
}

func knownBlockedOn(value BlockedOn) bool {
	switch value {
	case BlockedNone, BlockedOperator, BlockedCustomer, BlockedProvider, BlockedManufacturer:
		return true
	}
	return false
}

func knownVerification(value VerificationStatus) bool {
	return value == VerificationPending || value == VerificationPassed || value == VerificationFailed
}

func knownReturn(value ReturnToServiceStatus) bool {
	return value == ReturnPending || value == ReturnApproved || value == ReturnRejected || value == ReturnNotApplicable
}

func ticketKey(ref ExternalRef) string {
	return ref.System + "\x00" + ref.Provider + "\x00" + ref.TicketID
}

func cloneTime(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	cloned := value.UTC()
	return &cloned
}
