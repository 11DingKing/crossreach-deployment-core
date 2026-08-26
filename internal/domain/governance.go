package domain

import "time"

type AcceptanceConclusion string

const (
	AcceptancePassed      AcceptanceConclusion = "passed"
	AcceptanceConditional AcceptanceConclusion = "conditional"
	AcceptanceRejected    AcceptanceConclusion = "rejected"
)

type Acceptance struct {
	ID                string
	ProjectID         string
	DeviceBatchID     string
	InspectorID       string
	Phase             string
	Conclusion        AcceptanceConclusion
	EvidenceReference string
	Version           int64
	CreatedAt         time.Time
}

type MaintenanceCase struct {
	ID            string
	ProjectID     string
	DeviceBatchID string
	OpenedBy      string
	Severity      string
	Status        string
	Resolution    string
	Version       int64
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

type AuditEvent struct {
	ID             string
	OrganizationID string
	ActorUserID    string
	RequestID      string
	Action         string
	ObjectType     string
	ObjectID       string
	Outcome        string
	Detail         []byte
	CreatedAt      time.Time
}

type Job struct {
	ID          string
	ProjectID   string
	Kind        string
	Payload     []byte
	Status      string
	Attempts    int
	AvailableAt time.Time
	LeaseOwner  string
	LeaseUntil  *time.Time
	LastError   string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}
