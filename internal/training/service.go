package training

import (
	"context"
	"time"

	"github.com/11DingKing/crossreach-deployment-core/internal/apperr"
	"github.com/11DingKing/crossreach-deployment-core/internal/audit"
	"github.com/11DingKing/crossreach-deployment-core/internal/domain"
	"github.com/11DingKing/crossreach-deployment-core/internal/repository"
)

type Service struct {
	repo     repository.Training
	projects repository.Projects
	now      func() time.Time
}

type CreateInput struct {
	ProjectID string    `json:"project_id"`
	SiteID    string    `json:"site_id"`
	TrainerID string    `json:"trainer_id"`
	Capacity  int       `json:"capacity"`
	StartsAt  time.Time `json:"starts_at"`
}

func New(repo repository.Training, projects repository.Projects, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{repo: repo, projects: projects, now: now}
}

func (s *Service) Create(ctx context.Context, principal domain.Principal, input CreateInput) (domain.TrainingSession, error) {
	if !domain.CanTrain(principal.Role) {
		return domain.TrainingSession{}, apperr.New(apperr.CodeForbidden, "role cannot create training sessions")
	}
	project, err := s.projects.GetProject(ctx, input.ProjectID)
	if err != nil {
		return domain.TrainingSession{}, err
	}
	if principal.Region != project.Region || principal.OrganizationID != project.OwnerOrganizationID {
		return domain.TrainingSession{}, apperr.New(apperr.CodeForbidden, "training is outside actor organization or region")
	}
	if project.ContractStage != domain.ContractDelivering && project.ContractStage != domain.ContractWarranty {
		return domain.TrainingSession{}, apperr.New(apperr.CodeState, "training requires delivery or warranty stage")
	}
	site, err := s.projects.GetSite(ctx, input.SiteID)
	if err != nil {
		return domain.TrainingSession{}, err
	}
	if site.ProjectID != project.ID || !site.ReadyForOperation() {
		return domain.TrainingSession{}, apperr.New(apperr.CodeState, "training site is not operational")
	}
	if input.Capacity < 1 || input.Capacity > 500 || input.StartsAt.Before(s.now()) {
		return domain.TrainingSession{}, apperr.New(apperr.CodeInvalid, "training capacity or start time is invalid")
	}
	id, err := domain.NewID("trn")
	if err != nil {
		return domain.TrainingSession{}, err
	}
	now := s.now().UTC()
	session := domain.TrainingSession{ID: id, ProjectID: project.ID, SiteID: site.ID,
		TrainerID: input.TrainerID, Capacity: input.Capacity, Status: "open",
		StartsAt: input.StartsAt.UTC(), Version: 1}
	event, err := audit.Event(ctx, principal, "training.create", "training_session", id,
		"success", map[string]any{"capacity": input.Capacity, "site_id": site.ID}, now)
	if err != nil {
		return domain.TrainingSession{}, err
	}
	if err := s.repo.CreateTraining(ctx, session, event); err != nil {
		return domain.TrainingSession{}, err
	}
	return session, nil
}

func (s *Service) Enroll(ctx context.Context, principal domain.Principal, sessionID, participantID string, version int64) (domain.TrainingEnrollment, error) {
	if principal.Role != domain.RoleTrainer && principal.Role != domain.RolePartner && principal.Role != domain.RoleBeneficiary {
		return domain.TrainingEnrollment{}, apperr.New(apperr.CodeForbidden, "role cannot enroll training participants")
	}
	session, err := s.repo.GetTraining(ctx, sessionID)
	if err != nil {
		return domain.TrainingEnrollment{}, err
	}
	project, err := s.projects.GetProject(ctx, session.ProjectID)
	if err != nil {
		return domain.TrainingEnrollment{}, err
	}
	if principal.Region != project.Region {
		return domain.TrainingEnrollment{}, apperr.New(apperr.CodeForbidden, "training is outside actor region")
	}
	allowedOrg := principal.OrganizationID == project.OwnerOrganizationID || principal.OrganizationID == project.PartnerOrganizationID || principal.OrganizationID == project.BeneficiaryID
	if !allowedOrg {
		return domain.TrainingEnrollment{}, apperr.New(apperr.CodeForbidden, "organization is not a training project party")
	}
	id, err := domain.NewID("enr")
	if err != nil {
		return domain.TrainingEnrollment{}, err
	}
	now := s.now().UTC()
	enrollment := domain.TrainingEnrollment{ID: id, SessionID: session.ID,
		ParticipantID: participantID, Status: "enrolled", CreatedAt: now}
	event, err := audit.Event(ctx, principal, "training.enroll", "training_enrollment", id,
		"success", map[string]any{"session_id": session.ID, "participant_id": participantID}, now)
	if err != nil {
		return domain.TrainingEnrollment{}, err
	}
	if err := s.repo.ClaimTrainingSeat(ctx, session.ID, version); err != nil {
		return domain.TrainingEnrollment{}, err
	}
	if err := s.repo.CreateTrainingEnrollment(ctx, enrollment, event); err != nil {
		return domain.TrainingEnrollment{}, err
	}
	return enrollment, nil
}
