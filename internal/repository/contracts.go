package repository

import (
	"context"
	"time"

	"github.com/11DingKing/crossreach-deployment-core/internal/domain"
)

type Identity interface {
	BootstrapIdentity(context.Context, []domain.Organization, []domain.User) error
	CreateOrganization(context.Context, domain.Organization) error
	CreateUser(context.Context, domain.User) error
	FindUserByEmail(context.Context, string) (domain.User, error)
	CreateSession(context.Context, domain.Session) error
	FindSessionByTokenHash(context.Context, []byte, time.Time) (domain.Session, domain.User, error)
	TouchSession(context.Context, string, time.Time) error
	RevokeSession(context.Context, string, time.Time) error
}

type Projects interface {
	CreateProject(context.Context, domain.Project, domain.Site, domain.AuditEvent) error
	GetProject(context.Context, string) (domain.Project, error)
	ListProjects(context.Context, string, domain.Principal, int, string) ([]domain.Project, string, error)
	TransitionProject(context.Context, string, int64, domain.ProjectStatus, domain.ContractStage, domain.AuditEvent) (domain.Project, error)
	GetSite(context.Context, string) (domain.Site, error)
	UpdateSiteReadiness(context.Context, domain.Site, int64, domain.AuditEvent) (domain.Site, error)
}

type Deliveries interface {
	CreateBatch(context.Context, domain.DeviceBatch, domain.Milestone, domain.AuditEvent) error
	GetBatch(context.Context, string) (domain.DeviceBatch, error)
	TransitionBatch(context.Context, string, int64, domain.BatchStatus, domain.AuditEvent) (domain.DeviceBatch, error)
	ConfirmArrival(context.Context, ArrivalRecord) (domain.DeviceBatch, error)
	BeginInstallation(context.Context, string, int64, domain.AuditEvent) (domain.DeviceBatch, error)
}

type ArrivalRecord struct {
	BatchID          string
	ExpectedVersion  int64
	CustomsReference string
	ArrivedAt        time.Time
	MilestoneID      string
	OrganizationID   string
	IdempotencyKey   string
	RequestHash      []byte
	ReceiptExpiresAt time.Time
	Audit            domain.AuditEvent
	Job              domain.Job
}

type Resources interface {
	CreateInventory(context.Context, domain.InventoryItem) error
	GetInventory(context.Context, string) (domain.InventoryItem, error)
	ReserveInventory(context.Context, domain.ResourceReservation, int64, domain.AuditEvent) error
	ClaimInventoryCapacity(context.Context, string, int, int64, time.Time) error
	CreateResourceReservation(context.Context, domain.ResourceReservation, domain.AuditEvent) error
	ReleaseReservation(context.Context, string, int64, domain.AuditEvent) error
	AssignEngineer(context.Context, domain.EngineerAssignment, domain.AuditEvent) error
}

type Training interface {
	CreateTraining(context.Context, domain.TrainingSession, domain.AuditEvent) error
	GetTraining(context.Context, string) (domain.TrainingSession, error)
	Enroll(context.Context, domain.TrainingEnrollment, int64, domain.AuditEvent) error
}

type Governance interface {
	CreateAcceptance(context.Context, domain.Acceptance, domain.AuditEvent) error
	ListAcceptances(context.Context, string) ([]domain.Acceptance, error)
	OpenMaintenance(context.Context, domain.MaintenanceCase, domain.AuditEvent) error
	ResolveMaintenance(context.Context, string, int64, string, domain.AuditEvent) error
	CountOpenMaintenance(context.Context, string) (int, error)
}

type Jobs interface {
	EnqueueJob(context.Context, domain.Job) error
	ClaimJobs(context.Context, string, time.Time, time.Duration, int) ([]domain.Job, error)
	CompleteJob(context.Context, string, string, time.Time) error
	RetryJob(context.Context, string, string, time.Time, time.Time, string, bool) error
}

type Idempotency interface {
	LoadIdempotency(context.Context, string, string, string, string, time.Time) ([]byte, int, []byte, bool, error)
	SaveIdempotency(context.Context, string, string, string, string, []byte, int, []byte, time.Time) error
}
