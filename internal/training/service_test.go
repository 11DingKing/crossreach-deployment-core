package training_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/11DingKing/crossreach-deployment-core/internal/apperr"
	"github.com/11DingKing/crossreach-deployment-core/internal/domain"
	"github.com/11DingKing/crossreach-deployment-core/internal/storage/sqlite"
	trainingsvc "github.com/11DingKing/crossreach-deployment-core/internal/training"
)

func trainingFixture(t *testing.T) (*trainingsvc.Service, *sqlite.Store, domain.TrainingSession) {
	t.Helper()
	store, err := sqlite.Open(context.Background(), filepath.Join(t.TempDir(), "training.db"))
	if err != nil {
		t.Fatalf("sqlite.Open() error = %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	now := time.Date(2026, 8, 26, 10, 30, 0, 0, time.UTC)
	organizations := []domain.Organization{
		{ID: "org_robot", Name: "Robot Company", Kind: domain.OrganizationRobotCompany, Region: "AFRICA", CreatedAt: now},
		{ID: "org_partner", Name: "Local Partner", Kind: domain.OrganizationLocalPartner, Region: "AFRICA", CreatedAt: now},
		{ID: "org_beneficiary", Name: "Beneficiary", Kind: domain.OrganizationBeneficiary, Region: "AFRICA", CreatedAt: now},
	}
	for _, organization := range organizations {
		if err := store.CreateOrganization(context.Background(), organization); err != nil {
			t.Fatalf("CreateOrganization(%s) error = %v", organization.ID, err)
		}
	}
	users := []domain.User{
		{ID: "usr_coordinator", OrganizationID: "org_robot", Email: "coordinator@example.test", PasswordHash: []byte("hash"), Role: domain.RoleCoordinator, Region: "AFRICA", Active: true, CreatedAt: now},
		{ID: "usr_trainer", OrganizationID: "org_robot", Email: "trainer@example.test", PasswordHash: []byte("hash"), Role: domain.RoleTrainer, Region: "AFRICA", Active: true, CreatedAt: now},
		{ID: "usr_participant", OrganizationID: "org_beneficiary", Email: "participant@example.test", PasswordHash: []byte("hash"), Role: domain.RoleBeneficiary, Region: "AFRICA", Active: true, CreatedAt: now},
		{ID: "usr_waitlist", OrganizationID: "org_beneficiary", Email: "waitlist@example.test", PasswordHash: []byte("hash"), Role: domain.RoleBeneficiary, Region: "AFRICA", Active: true, CreatedAt: now},
	}
	for _, user := range users {
		if err := store.CreateUser(context.Background(), user); err != nil {
			t.Fatalf("CreateUser(%s) error = %v", user.ID, err)
		}
	}
	project := domain.Project{
		ID: "prj_training", Code: "AFR-001", OwnerOrganizationID: "org_robot",
		PartnerOrganizationID: "org_partner", BeneficiaryID: "org_beneficiary",
		Region: "AFRICA", Status: domain.ProjectActive, ContractStage: domain.ContractDelivering,
		Version: 1, CreatedAt: now, UpdatedAt: now,
	}
	site := domain.Site{
		ID: "site_training", ProjectID: project.ID, Name: "Farm Machinery Hall",
		CountryCode: "KE", PowerReady: true, NetworkReady: true, SafetyReady: true,
		Version: 1, UpdatedAt: now,
	}
	audit := domain.AuditEvent{ID: "audit-project-create", OrganizationID: "org_robot",
		ActorUserID: "usr_coordinator", RequestID: "request-1", Action: "project.create",
		ObjectType: "project", ObjectID: project.ID, Outcome: "success",
		Detail: []byte(`{}`), CreatedAt: now}
	if err := store.CreateProject(context.Background(), project, site, audit); err != nil {
		t.Fatalf("CreateProject() error = %v", err)
	}

	service := trainingsvc.New(store, store, func() time.Time { return now })
	trainer := domain.Principal{UserID: "usr_trainer", OrganizationID: "org_robot",
		Role: domain.RoleTrainer, Region: "AFRICA"}
	session, err := service.Create(context.Background(), trainer, trainingsvc.CreateInput{
		ProjectID: project.ID, SiteID: site.ID, TrainerID: "usr_trainer",
		Capacity: 2, StartsAt: now.Add(24 * time.Hour),
	})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	return service, store, session
}

// TestEnrollDuplicateParticipantDoesNotLeakSeat reproduces the reported field
// issue: a trainer resubmitting an already-enrolled learner receives a conflict,
// yet the session must not lose a seat or advance its version, so a later
// eligible learner can still enroll with the observed version.
func TestEnrollDuplicateParticipantDoesNotLeakSeat(t *testing.T) {
	service, store, session := trainingFixture(t)
	ctx := context.Background()
	var err error
	trainer := domain.Principal{UserID: "usr_trainer", OrganizationID: "org_robot",
		Role: domain.RoleTrainer, Region: "AFRICA"}

	_, err = service.Enroll(ctx, trainer, session.ID, "usr_participant", session.Version)
	if err != nil {
		t.Fatalf("Enroll(first) error = %v", err)
	}
	afterFirst, err := store.GetTraining(ctx, session.ID)
	if err != nil {
		t.Fatalf("GetTraining() after first error = %v", err)
	}
	if afterFirst.Enrolled != 1 || afterFirst.Version != session.Version+1 {
		t.Fatalf("after first enroll = %#v", afterFirst)
	}

	_, err = service.Enroll(ctx, trainer, session.ID, "usr_participant", afterFirst.Version)
	if !apperr.IsCode(err, apperr.CodeConflict) {
		t.Fatalf("Enroll(duplicate) error = %v, want conflict", err)
	}
	afterDuplicate, err := store.GetTraining(ctx, session.ID)
	if err != nil {
		t.Fatalf("GetTraining() after duplicate error = %v", err)
	}
	if afterDuplicate.Enrolled != afterFirst.Enrolled || afterDuplicate.Version != afterFirst.Version {
		t.Fatalf("duplicate enrollment leaked state: enrolled=%d version=%d, want enrolled=%d version=%d",
			afterDuplicate.Enrolled, afterDuplicate.Version, afterFirst.Enrolled, afterFirst.Version)
	}

	// The rejected duplicate must not cost the waitlisted learner their seat.
	waitlisted, err := service.Enroll(ctx, trainer, session.ID, "usr_waitlist", afterFirst.Version)
	if err != nil {
		t.Fatalf("Enroll(waitlisted) error = %v", err)
	}
	if waitlisted.ParticipantID != "usr_waitlist" {
		t.Fatalf("waitlisted enrollment = %#v", waitlisted)
	}
	afterWaitlist, err := store.GetTraining(ctx, session.ID)
	if err != nil {
		t.Fatalf("GetTraining() after waitlisted error = %v", err)
	}
	if afterWaitlist.Enrolled != 2 || afterWaitlist.SeatsAvailable() != 0 || afterWaitlist.Version != afterFirst.Version+1 {
		t.Fatalf("after waitlisted enroll = %#v", afterWaitlist)
	}

	// Capacity control stays intact: the full session rejects a further learner.
	_, err = service.Enroll(ctx, trainer, session.ID, "usr_coordinator", afterWaitlist.Version)
	if !apperr.IsCode(err, apperr.CodeCapacity) {
		t.Fatalf("Enroll(full) error = %v, want capacity", err)
	}
}
