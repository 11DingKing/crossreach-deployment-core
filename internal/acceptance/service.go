package acceptance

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

type SubmitInput struct {
	ProjectID         string                      `json:"project_id"`
	DeviceBatchID     string                      `json:"device_batch_id"`
	Phase             string                      `json:"phase"`
	Conclusion        domain.AcceptanceConclusion `json:"conclusion"`
	EvidenceReference string                      `json:"evidence_reference"`
}

func New(repo repository.Governance, projects repository.Projects, deliveries repository.Deliveries, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{repo: repo, projects: projects, deliveries: deliveries, now: now}
}

func (s *Service) Submit(ctx context.Context, principal domain.Principal, input SubmitInput) (domain.Acceptance, error) {
	if !domain.CanInspect(principal.Role) {
		return domain.Acceptance{}, apperr.New(apperr.CodeForbidden, "only independent inspectors can submit acceptance conclusions")
	}
	project, err := s.projects.GetProject(ctx, input.ProjectID)
	if err != nil {
		return domain.Acceptance{}, err
	}
	if principal.Region != project.Region {
		return domain.Acceptance{}, apperr.New(apperr.CodeForbidden, "inspection is outside inspector region")
	}
	if principal.OrganizationID == project.OwnerOrganizationID || principal.OrganizationID == project.PartnerOrganizationID || principal.OrganizationID == project.BeneficiaryID {
		return domain.Acceptance{}, apperr.New(apperr.CodeForbidden, "project parties cannot act as independent inspectors")
	}
	batch, err := s.deliveries.GetBatch(ctx, input.DeviceBatchID)
	if err != nil {
		return domain.Acceptance{}, err
	}
	if batch.ProjectID != project.ID {
		return domain.Acceptance{}, apperr.New(apperr.CodeInvalid, "batch does not belong to acceptance project")
	}
	validConclusion := input.Conclusion == domain.AcceptancePassed || input.Conclusion == domain.AcceptanceConditional || input.Conclusion == domain.AcceptanceRejected
	if !validConclusion || strings.TrimSpace(input.Phase) == "" || strings.TrimSpace(input.EvidenceReference) == "" {
		return domain.Acceptance{}, apperr.New(apperr.CodeInvalid, "phase, conclusion and evidence are required")
	}
	id, err := domain.NewID("acc")
	if err != nil {
		return domain.Acceptance{}, err
	}
	now := s.now().UTC()
	item := domain.Acceptance{ID: id, ProjectID: project.ID, DeviceBatchID: batch.ID,
		InspectorID: principal.UserID, Phase: strings.TrimSpace(input.Phase), Conclusion: input.Conclusion,
		EvidenceReference: strings.TrimSpace(input.EvidenceReference), Version: 1, CreatedAt: now}
	event, err := audit.Event(ctx, principal, "acceptance.submit", "acceptance", id,
		"success", map[string]any{"batch_id": batch.ID, "phase": item.Phase, "conclusion": item.Conclusion}, now)
	if err != nil {
		return domain.Acceptance{}, err
	}
	if err := s.repo.CreateAcceptance(ctx, item, event); err != nil {
		return domain.Acceptance{}, err
	}
	return item, nil
}

func (s *Service) List(ctx context.Context, principal domain.Principal, projectID string) ([]domain.Acceptance, error) {
	project, err := s.projects.GetProject(ctx, projectID)
	if err != nil {
		return nil, err
	}
	if principal.Region != project.Region {
		return nil, apperr.New(apperr.CodeForbidden, "acceptances are outside actor region")
	}
	return s.repo.ListAcceptances(ctx, projectID)
}
