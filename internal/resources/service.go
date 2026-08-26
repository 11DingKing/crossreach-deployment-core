package resources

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
	repo     repository.Resources
	projects repository.Projects
	now      func() time.Time
}

type ReserveInput struct {
	ProjectID        string        `json:"project_id"`
	InventoryItemID  string        `json:"inventory_item_id"`
	Quantity         int           `json:"quantity"`
	InventoryVersion int64         `json:"inventory_version"`
	HoldFor          time.Duration `json:"hold_for"`
}

type AssignmentInput struct {
	ProjectID  string    `json:"project_id"`
	EngineerID string    `json:"engineer_id"`
	Region     string    `json:"region"`
	StartsAt   time.Time `json:"starts_at"`
	EndsAt     time.Time `json:"ends_at"`
}

func New(repo repository.Resources, projects repository.Projects, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{repo: repo, projects: projects, now: now}
}

func (s *Service) AddInventory(ctx context.Context, principal domain.Principal, region, sku string, total int) (domain.InventoryItem, error) {
	if principal.Role != domain.RoleCoordinator {
		return domain.InventoryItem{}, apperr.New(apperr.CodeForbidden, "only coordinators can register deployment resources")
	}
	if principal.Region != region || total < 0 || strings.TrimSpace(sku) == "" {
		return domain.InventoryItem{}, apperr.New(apperr.CodeInvalid, "valid region, SKU and quantity are required")
	}
	id, err := domain.NewID("inv")
	if err != nil {
		return domain.InventoryItem{}, err
	}
	item := domain.InventoryItem{ID: id, OwnerOrganizationID: principal.OrganizationID,
		Region: region, SKU: strings.ToUpper(strings.TrimSpace(sku)), TotalQuantity: total,
		Version: 1, UpdatedAt: s.now().UTC()}
	if err := s.repo.CreateInventory(ctx, item); err != nil {
		return domain.InventoryItem{}, err
	}
	return item, nil
}

func (s *Service) Reserve(ctx context.Context, principal domain.Principal, input ReserveInput) (domain.ResourceReservation, error) {
	if principal.Role != domain.RoleCoordinator && principal.Role != domain.RolePartner {
		return domain.ResourceReservation{}, apperr.New(apperr.CodeForbidden, "role cannot reserve deployment resources")
	}
	project, err := s.projects.GetProject(ctx, input.ProjectID)
	if err != nil {
		return domain.ResourceReservation{}, err
	}
	if err := authorize(principal, project); err != nil {
		return domain.ResourceReservation{}, err
	}
	if project.Status != domain.ProjectActive || project.ContractStage == domain.ContractDraft {
		return domain.ResourceReservation{}, apperr.New(apperr.CodeState, "project is not active for resource reservation")
	}
	item, err := s.repo.GetInventory(ctx, input.InventoryItemID)
	if err != nil {
		return domain.ResourceReservation{}, err
	}
	if item.Region != project.Region || item.OwnerOrganizationID != project.OwnerOrganizationID {
		return domain.ResourceReservation{}, apperr.New(apperr.CodeForbidden, "inventory owner or region does not match project")
	}
	if input.Quantity <= 0 || input.HoldFor < time.Minute || input.HoldFor > 30*24*time.Hour {
		return domain.ResourceReservation{}, apperr.New(apperr.CodeInvalid, "reservation quantity or hold duration is invalid")
	}
	id, err := domain.NewID("res")
	if err != nil {
		return domain.ResourceReservation{}, err
	}
	now := s.now().UTC()
	reservation := domain.ResourceReservation{ID: id, ProjectID: project.ID,
		InventoryItemID: item.ID, Quantity: input.Quantity, Status: domain.ReservationHeld,
		Version: 1, ExpiresAt: now.Add(input.HoldFor), CreatedAt: now}
	event, err := audit.Event(ctx, principal, "resource.reserve", "resource_reservation", id,
		"success", map[string]any{"inventory_item_id": item.ID, "quantity": input.Quantity}, now)
	if err != nil {
		return domain.ResourceReservation{}, err
	}
	if err := s.repo.ReserveInventory(ctx, reservation, input.InventoryVersion, event); err != nil {
		return domain.ResourceReservation{}, err
	}
	return reservation, nil
}

func (s *Service) Release(ctx context.Context, principal domain.Principal, reservationID string, version int64) error {
	if !domain.CanManageProject(principal.Role) {
		return apperr.New(apperr.CodeForbidden, "role cannot release deployment resources")
	}
	now := s.now().UTC()
	event, err := audit.Event(ctx, principal, "resource.release", "resource_reservation", reservationID,
		"success", map[string]any{"expected_version": version}, now)
	if err != nil {
		return err
	}
	return s.repo.ReleaseReservation(ctx, reservationID, version, event)
}

func (s *Service) AssignEngineer(ctx context.Context, principal domain.Principal, input AssignmentInput) (domain.EngineerAssignment, error) {
	if principal.Role != domain.RoleCoordinator && principal.Role != domain.RolePartner {
		return domain.EngineerAssignment{}, apperr.New(apperr.CodeForbidden, "role cannot schedule engineers")
	}
	project, err := s.projects.GetProject(ctx, input.ProjectID)
	if err != nil {
		return domain.EngineerAssignment{}, err
	}
	if err := authorize(principal, project); err != nil {
		return domain.EngineerAssignment{}, err
	}
	if input.Region != project.Region || !input.EndsAt.After(input.StartsAt) || input.StartsAt.Before(s.now().Add(-time.Minute)) {
		return domain.EngineerAssignment{}, apperr.New(apperr.CodeInvalid, "engineer schedule is outside project region or time window")
	}
	id, err := domain.NewID("eng")
	if err != nil {
		return domain.EngineerAssignment{}, err
	}
	now := s.now().UTC()
	assignment := domain.EngineerAssignment{ID: id, ProjectID: project.ID, EngineerID: input.EngineerID,
		Region: input.Region, StartsAt: input.StartsAt.UTC(), EndsAt: input.EndsAt.UTC(),
		Status: "confirmed", CreatedAt: now}
	event, err := audit.Event(ctx, principal, "engineer.assign", "engineer_assignment", id,
		"success", map[string]any{"engineer_id": input.EngineerID, "starts_at": input.StartsAt}, now)
	if err != nil {
		return domain.EngineerAssignment{}, err
	}
	if err := s.repo.CheckEngineerAvailability(ctx, assignment.EngineerID, assignment.StartsAt, assignment.EndsAt); err != nil {
		return domain.EngineerAssignment{}, err
	}
	if err := s.repo.InsertEngineerAssignment(ctx, assignment, event); err != nil {
		return domain.EngineerAssignment{}, err
	}
	return assignment, nil
}

func authorize(principal domain.Principal, project domain.Project) error {
	if principal.Region != project.Region {
		return apperr.New(apperr.CodeForbidden, "project is outside actor region")
	}
	if principal.OrganizationID != project.OwnerOrganizationID && principal.OrganizationID != project.PartnerOrganizationID {
		return apperr.New(apperr.CodeForbidden, "organization cannot allocate project resources")
	}
	return nil
}
