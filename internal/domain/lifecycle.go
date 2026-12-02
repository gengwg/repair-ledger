package domain

var nextPhase = map[Phase]Phase{
	PhaseTriage:               PhaseProviderEngaged,
	PhaseProviderEngaged:      PhaseMaintenanceScheduled,
	PhaseMaintenanceScheduled: PhaseRepairComplete,
	PhaseRepairComplete:       PhaseVerification,
	PhaseVerification:         PhaseClosed,
}

func RelatedEditable(source Case) Editable {
	next := NormalizeEditable(source.Editable)
	next.Summary = "Related: " + source.Summary
	next.Phase = PhaseTriage
	next.BlockedOn = BlockedNone
	next.NextAction = "Triage the related recurrence"
	next.NextActionOwner = source.Owner
	next.NextActionDueAt = nil
	next.RequestedAction = ""
	next.CompletedAction = ""
	next.MaintenanceStart = nil
	next.MaintenanceEnd = nil
	next.VerificationStatus = VerificationPending
	next.VerificationSummary = ""
	next.ReturnToServiceStatus = ReturnPending
	for i := range next.Assets {
		for j := range next.Assets[i].Components {
			next.Assets[i].Components[j].ReplacementSerial = ""
			next.Assets[i].Components[j].ReplacementUUID = ""
		}
	}
	return next
}
