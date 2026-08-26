package maintenance

import (
	"context"
	"strings"
	"time"

	"github.com/11DingKing/crossreach-deployment-core/internal/apperr"
	"github.com/11DingKing/crossreach-deployment-core/internal/audit"
	"github.com/11DingKing/crossreach-deployment-core/internal/domain"
	"github.com/11DingKing/crossreach-deployment-core/internal/repository"
)

type Service struct {
	repo       repository.Governance
	projects   repository.Projects
	deliveries repository.Deliveries
	now        func() time.Time
}

func New(repo repository.Governance, projects repository.Projects, deliveries repository.Deliveries, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{repo: repo, projects: projects, deliveries: deliveries, now: now}
}

func (s *Service) Open(ctx context.Context, principal domain.Principal, projectID, batchID, severity string) (domain.MaintenanceCase, error) {
	project, err := s.projects.GetProject(ctx, projectID)
	if err != nil {
		return domain.MaintenanceCase{}, err
	}
	if principal.Region != project.Region || !isParty(principal.OrganizationID, project) {
		return domain.MaintenanceCase{}, apperr.New(apperr.CodeForbidden, "maintenance project is outside actor boundary")
	}
	batch, err := s.deliveries.GetBatch(ctx, batchID)
	if err != nil {
		return domain.MaintenanceCase{}, err
	}
	if batch.ProjectID != project.ID || (batch.Status != domain.BatchOperational && batch.Status != domain.BatchInstalling) {
		return domain.MaintenanceCase{}, apperr.New(apperr.CodeState, "batch is not maintainable in its current project state")
	}
	switch severity {
	case "low", "medium", "high", "critical":
	default:
		return domain.MaintenanceCase{}, apperr.New(apperr.CodeInvalid, "maintenance severity is invalid")
	}
	id, err := domain.NewID("mnt")
	if err != nil {
		return domain.MaintenanceCase{}, err
	}
	now := s.now().UTC()
	item := domain.MaintenanceCase{ID: id, ProjectID: project.ID, DeviceBatchID: batch.ID,
		OpenedBy: principal.UserID, Severity: severity, Status: "open", Version: 1,
		CreatedAt: now, UpdatedAt: now}
	event, err := audit.Event(ctx, principal, "maintenance.open", "maintenance_case", id,
		"success", map[string]any{"batch_id": batch.ID, "severity": severity}, now)
	if err != nil {
		return domain.MaintenanceCase{}, err
	}
	if err := s.repo.OpenMaintenance(ctx, item, event); err != nil {
		return domain.MaintenanceCase{}, err
	}
	return item, nil
}

func (s *Service) Resolve(ctx context.Context, principal domain.Principal, id string, version int64, resolution string) error {
	if principal.Role != domain.RoleEngineer && principal.Role != domain.RoleCoordinator {
		return apperr.New(apperr.CodeForbidden, "role cannot resolve maintenance cases")
	}
	if strings.TrimSpace(resolution) == "" {
		return apperr.New(apperr.CodeInvalid, "maintenance resolution is required")
	}
	now := s.now().UTC()
	event, err := audit.Event(ctx, principal, "maintenance.resolve", "maintenance_case", id,
		"success", map[string]any{"expected_version": version}, now)
	if err != nil {
		return err
	}
	return s.repo.ResolveMaintenance(ctx, id, version, strings.TrimSpace(resolution), event)
}

func (s *Service) PrepareExit(ctx context.Context, principal domain.Principal, projectID string, version int64) (domain.Project, error) {
	project, err := s.projects.GetProject(ctx, projectID)
	if err != nil {
		return domain.Project{}, err
	}
	if principal.Role != domain.RoleCoordinator || principal.OrganizationID != project.OwnerOrganizationID || principal.Region != project.Region {
		return domain.Project{}, apperr.New(apperr.CodeForbidden, "only the owning coordinator can prepare project exit")
	}
	open, err := s.repo.CountOpenMaintenance(ctx, project.ID)
	if err != nil {
		return domain.Project{}, err
	}
	if open > 0 {
		return domain.Project{}, apperr.New(apperr.CodeState, "open maintenance cases block project exit")
	}
	if project.Status != domain.ProjectActive && project.Status != domain.ProjectOnHold {
		return domain.Project{}, apperr.New(apperr.CodeState, "project state cannot enter exit")
	}
	now := s.now().UTC()
	event, err := audit.Event(ctx, principal, "project.exit.prepare", "project", project.ID,
		"success", map[string]any{"open_maintenance": open}, now)
	if err != nil {
		return domain.Project{}, err
	}
	return s.projects.TransitionProject(ctx, project.ID, version, domain.ProjectClosing, domain.ContractExit, event)
}

func isParty(organizationID string, project domain.Project) bool {
	return organizationID == project.OwnerOrganizationID || organizationID == project.PartnerOrganizationID || organizationID == project.BeneficiaryID
}
