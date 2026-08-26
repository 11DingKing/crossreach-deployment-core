package projects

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
	repo repository.Projects
	now  func() time.Time
}

type CreateInput struct {
	Code                  string `json:"code"`
	PartnerOrganizationID string `json:"partner_organization_id"`
	BeneficiaryID         string `json:"beneficiary_id"`
	Region                string `json:"region"`
	SiteName              string `json:"site_name"`
	CountryCode           string `json:"country_code"`
}

func New(repo repository.Projects, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{repo: repo, now: now}
}

func (s *Service) Create(ctx context.Context, principal domain.Principal, input CreateInput) (domain.Project, domain.Site, error) {
	if principal.Role != domain.RoleCoordinator {
		return domain.Project{}, domain.Site{}, apperr.New(apperr.CodeForbidden, "only robot company coordinators can create projects")
	}
	if principal.Region != input.Region {
		return domain.Project{}, domain.Site{}, apperr.New(apperr.CodeForbidden, "project region is outside the coordinator boundary")
	}
	projectID, err := domain.NewID("prj")
	if err != nil {
		return domain.Project{}, domain.Site{}, err
	}
	siteID, err := domain.NewID("site")
	if err != nil {
		return domain.Project{}, domain.Site{}, err
	}
	now := s.now().UTC()
	project := domain.Project{
		ID: projectID, Code: strings.ToUpper(strings.TrimSpace(input.Code)),
		OwnerOrganizationID:   principal.OrganizationID,
		PartnerOrganizationID: input.PartnerOrganizationID,
		BeneficiaryID:         input.BeneficiaryID, Region: input.Region,
		ContractStage: domain.ContractDraft, Status: domain.ProjectPlanned,
		Version: 1, CreatedAt: now, UpdatedAt: now,
	}
	if err := domain.ValidateProject(project); err != nil {
		return domain.Project{}, domain.Site{}, apperr.Wrap(apperr.CodeInvalid, "invalid project", err)
	}
	if strings.TrimSpace(input.SiteName) == "" || len(strings.TrimSpace(input.CountryCode)) != 2 {
		return domain.Project{}, domain.Site{}, apperr.New(apperr.CodeInvalid, "site name and two-letter country code are required")
	}
	site := domain.Site{ID: siteID, ProjectID: projectID, Name: strings.TrimSpace(input.SiteName),
		CountryCode: strings.ToUpper(input.CountryCode), Version: 1, UpdatedAt: now}
	event, err := audit.Event(ctx, principal, "project.create", "project", projectID, "success",
		map[string]any{"code": project.Code, "region": project.Region, "site_id": siteID}, now)
	if err != nil {
		return domain.Project{}, domain.Site{}, err
	}
	if err := s.repo.CreateProject(ctx, project, site, event); err != nil {
		return domain.Project{}, domain.Site{}, err
	}
	return project, site, nil
}

func (s *Service) Get(ctx context.Context, principal domain.Principal, id string) (domain.Project, error) {
	project, err := s.repo.GetProject(ctx, id)
	if err != nil {
		return domain.Project{}, err
	}
	if err := authorize(principal, project); err != nil {
		return domain.Project{}, err
	}
	return project, nil
}

func (s *Service) List(ctx context.Context, principal domain.Principal, status string, limit int, cursor string) ([]domain.Project, string, error) {
	return s.repo.ListProjects(ctx, status, principal, limit, cursor)
}

func (s *Service) Transition(ctx context.Context, principal domain.Principal, id string, version int64, to domain.ProjectStatus, stage domain.ContractStage) (domain.Project, error) {
	project, err := s.Get(ctx, principal, id)
	if err != nil {
		return domain.Project{}, err
	}
	if !domain.CanManageProject(principal.Role) {
		return domain.Project{}, apperr.New(apperr.CodeForbidden, "role cannot transition project")
	}
	if !domain.CanTransitionProject(project.Status, to) {
		return domain.Project{}, apperr.New(apperr.CodeState, "project status transition is not allowed")
	}
	if !validStageProgression(project.ContractStage, stage) {
		return domain.Project{}, apperr.New(apperr.CodeState, "contract stage cannot move backward")
	}
	now := s.now().UTC()
	event, err := audit.Event(ctx, principal, "project.transition", "project", id, "success",
		map[string]any{"from": project.Status, "to": to, "stage": stage, "expected_version": version}, now)
	if err != nil {
		return domain.Project{}, err
	}
	return s.repo.TransitionProject(ctx, id, version, to, stage, event)
}

func (s *Service) UpdateSiteReadiness(ctx context.Context, principal domain.Principal, siteID string, version int64, power, network, safety bool) (domain.Site, error) {
	if principal.Role != domain.RolePartner && principal.Role != domain.RoleEngineer {
		return domain.Site{}, apperr.New(apperr.CodeForbidden, "role cannot update site readiness")
	}
	site, err := s.repo.GetSite(ctx, siteID)
	if err != nil {
		return domain.Site{}, err
	}
	project, err := s.Get(ctx, principal, site.ProjectID)
	if err != nil {
		return domain.Site{}, err
	}
	if project.Region != principal.Region {
		return domain.Site{}, apperr.New(apperr.CodeForbidden, "site region is outside the actor boundary")
	}
	now := s.now().UTC()
	site.PowerReady, site.NetworkReady, site.SafetyReady = power, network, safety
	site.UpdatedAt = now
	event, err := audit.Event(ctx, principal, "site.readiness.update", "site", site.ID, "success",
		map[string]any{"power": power, "network": network, "safety": safety}, now)
	if err != nil {
		return domain.Site{}, err
	}
	return s.repo.UpdateSiteReadiness(ctx, site, version, event)
}

func authorize(principal domain.Principal, project domain.Project) error {
	if principal.Region != project.Region {
		return apperr.New(apperr.CodeForbidden, "project region is outside actor boundary")
	}
	if principal.Role == domain.RoleInspector {
		return nil
	}
	if principal.OrganizationID != project.OwnerOrganizationID &&
		principal.OrganizationID != project.PartnerOrganizationID &&
		principal.OrganizationID != project.BeneficiaryID {
		return apperr.New(apperr.CodeForbidden, "organization is not a project party")
	}
	return nil
}

func validStageProgression(from, to domain.ContractStage) bool {
	rank := map[domain.ContractStage]int{
		domain.ContractDraft: 0, domain.ContractMobilizing: 1, domain.ContractDelivering: 2,
		domain.ContractWarranty: 3, domain.ContractExit: 4, domain.ContractClosed: 5,
	}
	return rank[to] >= rank[from]
}
