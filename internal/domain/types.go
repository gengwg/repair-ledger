package domain

import "time"

type Phase string

const (
	PhaseTriage               Phase = "triage"
	PhaseProviderEngaged      Phase = "provider_engaged"
	PhaseMaintenanceScheduled Phase = "maintenance_scheduled"
	PhaseRepairComplete       Phase = "repair_complete"
	PhaseVerification         Phase = "verification"
	PhaseClosed               Phase = "closed"
)

type BlockedOn string

const (
	BlockedNone         BlockedOn = "none"
	BlockedOperator     BlockedOn = "operator"
	BlockedCustomer     BlockedOn = "customer"
	BlockedProvider     BlockedOn = "provider"
	BlockedManufacturer BlockedOn = "manufacturer"
)

type VerificationStatus string

const (
	VerificationPending VerificationStatus = "pending"
	VerificationPassed  VerificationStatus = "passed"
	VerificationFailed  VerificationStatus = "failed"
)

type ReturnToServiceStatus string

const (
	ReturnPending       ReturnToServiceStatus = "pending"
	ReturnApproved      ReturnToServiceStatus = "approved"
	ReturnRejected      ReturnToServiceStatus = "rejected"
	ReturnNotApplicable ReturnToServiceStatus = "not_applicable"
)

type View string

const (
	ViewActive  View = "active"
	ViewOverdue View = "overdue"
	ViewClosed  View = "closed"
	ViewAll     View = "all"
)

type Component struct {
	Kind              string `json:"kind"`
	Slot              string `json:"slot,omitempty"`
	PCIAddress        string `json:"pciAddress,omitempty"`
	Serial            string `json:"serial,omitempty"`
	UUID              string `json:"uuid,omitempty"`
	ReplacementSerial string `json:"replacementSerial,omitempty"`
	ReplacementUUID   string `json:"replacementUuid,omitempty"`
}

type Asset struct {
	Facility        string      `json:"facility"`
	MachineHint     string      `json:"machineHint,omitempty"`
	ProviderAssetID string      `json:"providerAssetId,omitempty"`
	ChassisSerial   string      `json:"chassisSerial,omitempty"`
	SystemUUID      string      `json:"systemUuid,omitempty"`
	Components      []Component `json:"components,omitempty"`
}

type ExternalRef struct {
	System    string `json:"system"`
	Provider  string `json:"provider"`
	TicketID  string `json:"ticketId"`
	URL       string `json:"url,omitempty"`
	Role      string `json:"role,omitempty"`
	RawStatus string `json:"rawStatus,omitempty"`
}

type Editable struct {
	Summary               string                `json:"summary"`
	Description           string                `json:"description,omitempty"`
	Site                  string                `json:"site"`
	ContractingProvider   string                `json:"contractingProvider"`
	SiteOperator          string                `json:"siteOperator,omitempty"`
	Assets                []Asset               `json:"assets"`
	ExternalRefs          []ExternalRef         `json:"externalRefs,omitempty"`
	Owner                 string                `json:"owner"`
	NextAction            string                `json:"nextAction,omitempty"`
	NextActionOwner       string                `json:"nextActionOwner,omitempty"`
	NextActionDueAt       *time.Time            `json:"nextActionDueAt,omitempty"`
	RequestedAction       string                `json:"requestedAction,omitempty"`
	CompletedAction       string                `json:"completedAction,omitempty"`
	MaintenanceStart      *time.Time            `json:"maintenanceStart,omitempty"`
	MaintenanceEnd        *time.Time            `json:"maintenanceEnd,omitempty"`
	Phase                 Phase                 `json:"phase"`
	BlockedOn             BlockedOn             `json:"blockedOn"`
	VerificationStatus    VerificationStatus    `json:"verificationStatus"`
	VerificationSummary   string                `json:"verificationSummary,omitempty"`
	ReturnToServiceStatus ReturnToServiceStatus `json:"returnToServiceStatus"`
}

type Event struct {
	Time    time.Time `json:"time"`
	Actor   string    `json:"actor"`
	Type    string    `json:"type"`
	Summary string    `json:"summary"`
}

type Case struct {
	ID string `json:"id"`
	Editable
	RelatedCaseIDs []string  `json:"relatedCaseIds,omitempty"`
	Revision       int64     `json:"revision"`
	CreatedAt      time.Time `json:"createdAt"`
	UpdatedAt      time.Time `json:"updatedAt"`
	Events         []Event   `json:"events,omitempty"`
}

type ListOptions struct {
	View      View
	Phase     Phase
	BlockedOn BlockedOn
	Site      string
	Provider  string
	Owner     string
}

type DuplicateWarning struct {
	System   string   `json:"system"`
	Provider string   `json:"provider"`
	TicketID string   `json:"ticketId"`
	CaseIDs  []string `json:"caseIds"`
}
