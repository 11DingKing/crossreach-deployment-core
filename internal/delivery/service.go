package delivery

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"strings"
	"sync"
	"time"

	"github.com/11DingKing/crossreach-deployment-core/internal/apperr"
	"github.com/11DingKing/crossreach-deployment-core/internal/audit"
	"github.com/11DingKing/crossreach-deployment-core/internal/domain"
	"github.com/11DingKing/crossreach-deployment-core/internal/repository"
)

type Service struct {
	deliveries repository.Deliveries
	projects   repository.Projects
	now        func() time.Time
	siteMu     sync.Mutex
	sites      map[string]domain.Site
}

type CreateBatchInput struct {
	ProjectID    string    `json:"project_id"`
	SiteID       string    `json:"site_id"`
	SerialPrefix string    `json:"serial_prefix"`
	Quantity     int       `json:"quantity"`
	ArrivalDueAt time.Time `json:"arrival_due_at"`
}

type ConfirmArrivalInput struct {
	BatchID          string `json:"batch_id"`
	ExpectedVersion  int64  `json:"expected_version"`
	MilestoneID      string `json:"milestone_id"`
	CustomsReference string `json:"customs_reference"`
	IdempotencyKey   string `json:"-"`
}

func New(deliveries repository.Deliveries, projects repository.Projects, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{deliveries: deliveries, projects: projects, now: now, sites: make(map[string]domain.Site)}
}

func (s *Service) cachedSite(ctx context.Context, id string) (domain.Site, error) {
	s.siteMu.Lock()
	defer s.siteMu.Unlock()
	if site, ok := s.sites[id]; ok {
		return site, nil
	}
	site, err := s.projects.GetSite(ctx, id)
	if err != nil {
		return domain.Site{}, err
	}
	s.sites[id] = site
	return site, nil
}

func (s *Service) CreateBatch(ctx context.Context, principal domain.Principal, input CreateBatchInput) (domain.DeviceBatch, domain.Milestone, error) {
	if principal.Role != domain.RoleCoordinator {
		return domain.DeviceBatch{}, domain.Milestone{}, apperr.New(apperr.CodeForbidden, "only coordinators can create device batches")
	}
	project, err := s.projects.GetProject(ctx, input.ProjectID)
	if err != nil {
		return domain.DeviceBatch{}, domain.Milestone{}, err
	}
	if err := authorizeProject(principal, project); err != nil {
		return domain.DeviceBatch{}, domain.Milestone{}, err
	}
	if project.ContractStage != domain.ContractMobilizing && project.ContractStage != domain.ContractDelivering {
		return domain.DeviceBatch{}, domain.Milestone{}, apperr.New(apperr.CodeState, "contract is not mobilizing or delivering")
	}
	site, err := s.projects.GetSite(ctx, input.SiteID)
	if err != nil {
		return domain.DeviceBatch{}, domain.Milestone{}, err
	}
	if site.ProjectID != project.ID {
		return domain.DeviceBatch{}, domain.Milestone{}, apperr.New(apperr.CodeInvalid, "site does not belong to project")
	}
	if input.Quantity <= 0 || strings.TrimSpace(input.SerialPrefix) == "" || input.ArrivalDueAt.IsZero() {
		return domain.DeviceBatch{}, domain.Milestone{}, apperr.New(apperr.CodeInvalid, "quantity, serial prefix and arrival due time are required")
	}
	batchID, err := domain.NewID("bat")
	if err != nil {
		return domain.DeviceBatch{}, domain.Milestone{}, err
	}
	milestoneID, err := domain.NewID("mil")
	if err != nil {
		return domain.DeviceBatch{}, domain.Milestone{}, err
	}
	now := s.now().UTC()
	batch := domain.DeviceBatch{ID: batchID, ProjectID: project.ID, SiteID: site.ID,
		SerialPrefix: strings.ToUpper(strings.TrimSpace(input.SerialPrefix)), Quantity: input.Quantity,
		Status: domain.BatchPrepared, Version: 1, CreatedAt: now, UpdatedAt: now}
	milestone := domain.Milestone{ID: milestoneID, ProjectID: project.ID, DeviceBatchID: batch.ID,
		Kind: "arrival", Status: domain.MilestonePending, DueAt: input.ArrivalDueAt.UTC(), Version: 1}
	event, err := audit.Event(ctx, principal, "device_batch.create", "device_batch", batch.ID,
		"success", map[string]any{"quantity": batch.Quantity, "site_id": site.ID}, now)
	if err != nil {
		return domain.DeviceBatch{}, domain.Milestone{}, err
	}
	if err := s.deliveries.CreateBatch(ctx, batch, milestone, event); err != nil {
		return domain.DeviceBatch{}, domain.Milestone{}, err
	}
	return batch, milestone, nil
}

func (s *Service) Advance(ctx context.Context, principal domain.Principal, batchID string, version int64, to domain.BatchStatus) (domain.DeviceBatch, error) {
	batch, project, err := s.loadAuthorized(ctx, principal, batchID)
	if err != nil {
		return domain.DeviceBatch{}, err
	}
	if principal.Role != domain.RoleCoordinator && principal.Role != domain.RolePartner {
		return domain.DeviceBatch{}, apperr.New(apperr.CodeForbidden, "role cannot advance shipment state")
	}
	if !domain.CanTransitionBatch(batch.Status, to) || to == domain.BatchArrived {
		return domain.DeviceBatch{}, apperr.New(apperr.CodeState, "batch transition requires another workflow or is not allowed")
	}
	now := s.now().UTC()
	event, err := audit.Event(ctx, principal, "device_batch.transition", "device_batch", batch.ID,
		"success", map[string]any{"project_id": project.ID, "from": batch.Status, "to": to}, now)
	if err != nil {
		return domain.DeviceBatch{}, err
	}
	return s.deliveries.TransitionBatch(ctx, batch.ID, version, to, event)
}

func (s *Service) ConfirmArrival(ctx context.Context, principal domain.Principal, input ConfirmArrivalInput) (domain.DeviceBatch, error) {
	if strings.TrimSpace(input.IdempotencyKey) == "" {
		return domain.DeviceBatch{}, apperr.New(apperr.CodeInvalid, "Idempotency-Key is required for arrival receipts")
	}
	batch, project, err := s.loadAuthorized(ctx, principal, input.BatchID)
	if err != nil {
		return domain.DeviceBatch{}, err
	}
	if principal.Role != domain.RoleCoordinator && principal.Role != domain.RolePartner {
		return domain.DeviceBatch{}, apperr.New(apperr.CodeForbidden, "role cannot confirm customs arrival")
	}
	if project.ContractStage != domain.ContractDelivering {
		return domain.DeviceBatch{}, apperr.New(apperr.CodeState, "contract is not in delivery stage")
	}
	site, err := s.projects.GetSite(ctx, batch.SiteID)
	if err != nil {
		return domain.DeviceBatch{}, err
	}
	if !site.ReadyForArrival() {
		return domain.DeviceBatch{}, apperr.New(apperr.CodeState, "site power and safety must be ready before arrival")
	}
	if strings.TrimSpace(input.CustomsReference) == "" || input.MilestoneID == "" {
		return domain.DeviceBatch{}, apperr.New(apperr.CodeInvalid, "customs reference and arrival milestone are required")
	}
	now := s.now().UTC()
	payload, _ := json.Marshal(struct {
		BatchID          string `json:"batch_id"`
		Version          int64  `json:"expected_version"`
		MilestoneID      string `json:"milestone_id"`
		CustomsReference string `json:"customs_reference"`
	}{input.BatchID, input.ExpectedVersion, input.MilestoneID, input.CustomsReference})
	fingerprint := sha256.Sum256(payload)
	jobID, err := domain.NewID("job")
	if err != nil {
		return domain.DeviceBatch{}, err
	}
	event, err := audit.Event(ctx, principal, "device_batch.arrival.confirm", "device_batch", batch.ID,
		"success", map[string]any{"customs_reference": input.CustomsReference}, now)
	if err != nil {
		return domain.DeviceBatch{}, err
	}
	jobPayload, _ := json.Marshal(map[string]string{"batch_id": batch.ID, "project_id": project.ID})
	record := repository.ArrivalRecord{
		BatchID: batch.ID, ExpectedVersion: input.ExpectedVersion,
		CustomsReference: strings.TrimSpace(input.CustomsReference), ArrivedAt: now,
		MilestoneID: input.MilestoneID, OrganizationID: principal.OrganizationID,
		IdempotencyKey: input.IdempotencyKey, RequestHash: fingerprint[:], ReceiptExpiresAt: now.Add(72 * time.Hour),
		Audit: event, Job: domain.Job{ID: jobID, ProjectID: project.ID, Kind: "reconcile_arrival",
			Payload: jobPayload, Status: "pending", AvailableAt: now, CreatedAt: now, UpdatedAt: now},
	}
	return s.deliveries.ConfirmArrival(ctx, record)
}

func (s *Service) BeginInstallation(ctx context.Context, principal domain.Principal, batchID string, version int64) (domain.DeviceBatch, error) {
	batch, _, err := s.loadAuthorized(ctx, principal, batchID)
	if err != nil {
		return domain.DeviceBatch{}, err
	}
	if principal.Role != domain.RoleEngineer && principal.Role != domain.RoleCoordinator {
		return domain.DeviceBatch{}, apperr.New(apperr.CodeForbidden, "role cannot begin installation")
	}
	site, err := s.cachedSite(ctx, batch.SiteID)
	if err != nil {
		return domain.DeviceBatch{}, err
	}
	if !site.ReadyForOperation() {
		return domain.DeviceBatch{}, apperr.New(apperr.CodeState, "site must be fully ready before installation")
	}
	now := s.now().UTC()
	event, err := audit.Event(ctx, principal, "device_batch.installation.begin", "device_batch", batch.ID,
		"success", map[string]any{"site_id": site.ID}, now)
	if err != nil {
		return domain.DeviceBatch{}, err
	}
	return s.deliveries.BeginInstallation(ctx, batch.ID, version, event)
}

func (s *Service) loadAuthorized(ctx context.Context, principal domain.Principal, batchID string) (domain.DeviceBatch, domain.Project, error) {
	batch, err := s.deliveries.GetBatch(ctx, batchID)
	if err != nil {
		return domain.DeviceBatch{}, domain.Project{}, err
	}
	project, err := s.projects.GetProject(ctx, batch.ProjectID)
	if err != nil {
		return domain.DeviceBatch{}, domain.Project{}, err
	}
	if err := authorizeProject(principal, project); err != nil {
		return domain.DeviceBatch{}, domain.Project{}, err
	}
	return batch, project, nil
}

func authorizeProject(principal domain.Principal, project domain.Project) error {
	if principal.Region != project.Region {
		return apperr.New(apperr.CodeForbidden, "project is outside actor region")
	}
	if principal.Role == domain.RoleInspector {
		return nil
	}
	if principal.OrganizationID != project.OwnerOrganizationID && principal.OrganizationID != project.PartnerOrganizationID && principal.OrganizationID != project.BeneficiaryID {
		return apperr.New(apperr.CodeForbidden, "organization is not a project party")
	}
	return nil
}
