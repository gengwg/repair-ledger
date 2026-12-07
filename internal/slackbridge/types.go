package slackbridge

import (
	"time"

	"repair-ledger/internal/domain"
)

type CaseSnapshot struct {
	ID                    string                       `json:"id"`
	Summary               string                       `json:"summary"`
	Site                  string                       `json:"site"`
	ContractingProvider   string                       `json:"contractingProvider"`
	Owner                 string                       `json:"owner"`
	Phase                 domain.Phase                 `json:"phase"`
	BlockedOn             domain.BlockedOn             `json:"blockedOn"`
	NextAction            string                       `json:"nextAction"`
	NextActionOwner       string                       `json:"nextActionOwner"`
	NextActionDueAt       *time.Time                   `json:"nextActionDueAt"`
	RequestedAction       string                       `json:"requestedAction"`
	CompletedAction       string                       `json:"completedAction"`
	VerificationStatus    domain.VerificationStatus    `json:"verificationStatus"`
	ReturnToServiceStatus domain.ReturnToServiceStatus `json:"returnToServiceStatus"`
	Revision              int64                        `json:"revision"`
	UpdatedAt             time.Time                    `json:"updatedAt"`
}
