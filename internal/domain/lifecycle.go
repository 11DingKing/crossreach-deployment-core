package domain

import (
	"fmt"
	"time"
)

type ContractStage string

const (
	ContractDraft      ContractStage = "draft"
	ContractMobilizing ContractStage = "mobilizing"
	ContractDelivering ContractStage = "delivering"
	ContractWarranty   ContractStage = "warranty"
	ContractExit       ContractStage = "exit"
	ContractClosed     ContractStage = "closed"
)

type ProjectStatus string

const (
	ProjectPlanned ProjectStatus = "planned"
	ProjectActive  ProjectStatus = "active"
	ProjectOnHold  ProjectStatus = "on_hold"
	ProjectClosing ProjectStatus = "closing"
	ProjectClosed  ProjectStatus = "closed"
)

type BatchStatus string

const (
	BatchPrepared    BatchStatus = "prepared"
	BatchInTransit   BatchStatus = "in_transit"
	BatchCustoms     BatchStatus = "customs"
	BatchArrived     BatchStatus = "arrived"
	BatchInstalling  BatchStatus = "installing"
	BatchOperational BatchStatus = "operational"
	BatchRetired     BatchStatus = "retired"
)

type MilestoneStatus string

const (
	MilestonePending   MilestoneStatus = "pending"
	MilestoneReady     MilestoneStatus = "ready"
	MilestoneCompleted MilestoneStatus = "completed"
	MilestoneBlocked   MilestoneStatus = "blocked"
)

type Project struct {
	ID                    string
	Code                  string
	OwnerOrganizationID   string
	PartnerOrganizationID string
	BeneficiaryID         string
	Region                string
	ContractStage         ContractStage
	Status                ProjectStatus
	Version               int64
	CreatedAt             time.Time
	UpdatedAt             time.Time
}

type Site struct {
	ID           string
	ProjectID    string
	Name         string
	CountryCode  string
	PowerReady   bool
	NetworkReady bool
	SafetyReady  bool
	Version      int64
	UpdatedAt    time.Time
}

func (s Site) ReadyForArrival() bool {
	return s.PowerReady && s.SafetyReady
}

func (s Site) ReadyForOperation() bool {
	return s.PowerReady && s.NetworkReady && s.SafetyReady
}

type DeviceBatch struct {
	ID               string
	ProjectID        string
	SiteID           string
	SerialPrefix     string
	Quantity         int
	Status           BatchStatus
	CustomsReference string
	ArrivedAt        *time.Time
	Version          int64
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

type Milestone struct {
	ID            string
	ProjectID     string
	DeviceBatchID string
	Kind          string
	Status        MilestoneStatus
	DueAt         time.Time
	CompletedAt   *time.Time
	Version       int64
}

func CanTransitionProject(from, to ProjectStatus) bool {
	allowed := map[ProjectStatus]map[ProjectStatus]bool{
		ProjectPlanned: {ProjectActive: true},
		ProjectActive:  {ProjectOnHold: true, ProjectClosing: true},
		ProjectOnHold:  {ProjectActive: true, ProjectClosing: true},
		ProjectClosing: {ProjectClosed: true, ProjectActive: true},
		ProjectClosed:  {},
	}
	return allowed[from][to]
}

func CanTransitionBatch(from, to BatchStatus) bool {
	allowed := map[BatchStatus]map[BatchStatus]bool{
		BatchPrepared:    {BatchInTransit: true},
		BatchInTransit:   {BatchCustoms: true},
		BatchCustoms:     {BatchArrived: true},
		BatchArrived:     {BatchInstalling: true},
		BatchInstalling:  {BatchOperational: true, BatchArrived: true},
		BatchOperational: {BatchRetired: true},
		BatchRetired:     {},
	}
	return allowed[from][to]
}

func ValidateProject(p Project) error {
	if p.Code == "" || p.OwnerOrganizationID == "" || p.PartnerOrganizationID == "" || p.BeneficiaryID == "" {
		return fmt.Errorf("project parties and code are required")
	}
	if p.OwnerOrganizationID == p.PartnerOrganizationID || p.OwnerOrganizationID == p.BeneficiaryID {
		return fmt.Errorf("project organizations must have distinct responsibilities")
	}
	if p.Region == "" {
		return fmt.Errorf("project region is required")
	}
	return nil
}
