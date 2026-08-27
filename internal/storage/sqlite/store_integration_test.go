package sqlite

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/11DingKing/crossreach-deployment-core/internal/apperr"
	"github.com/11DingKing/crossreach-deployment-core/internal/domain"
	"github.com/11DingKing/crossreach-deployment-core/internal/repository"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "crossreach.db")
	store, err := Open(context.Background(), path)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Errorf("Close() error = %v", err)
		}
	})
	return store
}

func fixedTime() time.Time {
	return time.Date(2026, time.August, 26, 10, 30, 0, 0, time.UTC)
}

func seedOrganizations(t *testing.T, store *Store) {
	t.Helper()
	organizations := []domain.Organization{
		{ID: "robot", Name: "Robot Company", Kind: domain.OrganizationRobotCompany, Region: "SEA", CreatedAt: fixedTime()},
		{ID: "partner", Name: "Local Partner", Kind: domain.OrganizationLocalPartner, Region: "SEA", CreatedAt: fixedTime()},
		{ID: "beneficiary", Name: "Beneficiary", Kind: domain.OrganizationBeneficiary, Region: "SEA", CreatedAt: fixedTime()},
		{ID: "inspector", Name: "Inspector", Kind: domain.OrganizationInspector, Region: "SEA", CreatedAt: fixedTime()},
	}
	for _, organization := range organizations {
		if err := store.CreateOrganization(context.Background(), organization); err != nil {
			t.Fatalf("CreateOrganization(%s) error = %v", organization.ID, err)
		}
	}
}

func seedUsers(t *testing.T, store *Store) {
	t.Helper()
	users := []domain.User{
		{ID: "coordinator", OrganizationID: "robot", Email: "coordinator@example.test", PasswordHash: []byte("hash"), Role: domain.RoleCoordinator, Region: "SEA", Active: true, CreatedAt: fixedTime()},
		{ID: "partner-user", OrganizationID: "partner", Email: "partner@example.test", PasswordHash: []byte("hash"), Role: domain.RolePartner, Region: "SEA", Active: true, CreatedAt: fixedTime()},
		{ID: "participant", OrganizationID: "beneficiary", Email: "participant@example.test", PasswordHash: []byte("hash"), Role: domain.RoleBeneficiary, Region: "SEA", Active: true, CreatedAt: fixedTime()},
		{ID: "engineer", OrganizationID: "robot", Email: "engineer@example.test", PasswordHash: []byte("hash"), Role: domain.RoleEngineer, Region: "SEA", Active: true, CreatedAt: fixedTime()},
		{ID: "trainer", OrganizationID: "robot", Email: "trainer@example.test", PasswordHash: []byte("hash"), Role: domain.RoleTrainer, Region: "SEA", Active: true, CreatedAt: fixedTime()},
		{ID: "inspector-user", OrganizationID: "inspector", Email: "inspector@example.test", PasswordHash: []byte("hash"), Role: domain.RoleInspector, Region: "SEA", Active: true, CreatedAt: fixedTime()},
	}
	for _, user := range users {
		if err := store.CreateUser(context.Background(), user); err != nil {
			t.Fatalf("CreateUser(%s) error = %v", user.ID, err)
		}
	}
}

func seedProject(t *testing.T, store *Store, status domain.ProjectStatus, stage domain.ContractStage, siteReady bool) (domain.Project, domain.Site) {
	t.Helper()
	project := domain.Project{
		ID: "project-1", Code: "SEA-001", OwnerOrganizationID: "robot",
		PartnerOrganizationID: "partner", BeneficiaryID: "beneficiary",
		Region: "SEA", Status: status, ContractStage: stage, Version: 1,
		CreatedAt: fixedTime(), UpdatedAt: fixedTime(),
	}
	site := domain.Site{
		ID: "site-1", ProjectID: project.ID, Name: "Assembly Hall",
		CountryCode: "VN", PowerReady: siteReady, NetworkReady: siteReady,
		SafetyReady: siteReady, Version: 1, UpdatedAt: fixedTime(),
	}
	audit := testAudit("project.create", "project", project.ID)
	if err := store.CreateProject(context.Background(), project, site, audit); err != nil {
		t.Fatalf("CreateProject() error = %v", err)
	}
	return project, site
}

func seedBatch(t *testing.T, store *Store, project domain.Project, site domain.Site) (domain.DeviceBatch, domain.Milestone) {
	t.Helper()
	batch := domain.DeviceBatch{
		ID: "batch-1", ProjectID: project.ID, SiteID: site.ID,
		SerialPrefix: "SEA-BOT", Quantity: 5, Status: domain.BatchPrepared,
		Version: 1, CreatedAt: fixedTime(), UpdatedAt: fixedTime(),
	}
	milestone := domain.Milestone{
		ID: "milestone-arrival", ProjectID: project.ID, DeviceBatchID: batch.ID,
		Kind: "arrival", Status: domain.MilestonePending,
		DueAt: fixedTime().Add(24 * time.Hour), Version: 1,
	}
	if err := store.CreateBatch(context.Background(), batch, milestone, testAudit("batch.create", "device_batch", batch.ID)); err != nil {
		t.Fatalf("CreateBatch() error = %v", err)
	}
	return batch, milestone
}

func testAudit(action, objectType, objectID string) domain.AuditEvent {
	return domain.AuditEvent{
		ID: fmt.Sprintf("audit-%s-%s", action, objectID), OrganizationID: "robot",
		ActorUserID: "coordinator", RequestID: "request-1", Action: action,
		ObjectType: objectType, ObjectID: objectID, Outcome: "success",
		Detail: []byte(`{"source":"test"}`), CreatedAt: fixedTime(),
	}
}

func TestMigrateCreatesAllRelationsAndIsRepeatable(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	if err := store.Migrate(ctx); err != nil {
		t.Fatalf("second Migrate() error = %v", err)
	}

	wantTables := []string{
		"organizations", "users", "sessions", "projects", "sites",
		"device_batches", "milestones", "inventory_items", "resource_reservations",
		"engineer_assignments", "training_sessions", "training_enrollments",
		"acceptances", "maintenance_cases", "outbox_jobs", "idempotency_keys",
		"audit_events", "schema_migrations",
	}
	for _, table := range wantTables {
		var count int
		err := store.db.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?`, table).Scan(&count)
		if err != nil {
			t.Fatalf("lookup table %s: %v", table, err)
		}
		if count != 1 {
			t.Errorf("table %s count = %d, want 1", table, count)
		}
	}

	var versions int
	if err := store.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations`).Scan(&versions); err != nil {
		t.Fatalf("migration count error = %v", err)
	}
	if versions != 2 {
		t.Fatalf("migration count = %d, want 2", versions)
	}
	if err := store.Ping(ctx); err != nil {
		t.Fatalf("Ping() error = %v", err)
	}
}

func TestPersistentStateSurvivesDatabaseReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "persistent.db")
	ctx := context.Background()
	first, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("first Open() error = %v", err)
	}
	seedOrganizations(t, first)
	seedUsers(t, first)
	project, _ := seedProject(t, first, domain.ProjectActive, domain.ContractDelivering, true)
	if err := first.Close(); err != nil {
		t.Fatalf("first Close() error = %v", err)
	}

	second, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("second Open() error = %v", err)
	}
	t.Cleanup(func() { _ = second.Close() })
	got, err := second.GetProject(ctx, project.ID)
	if err != nil {
		t.Fatalf("GetProject() after reopen error = %v", err)
	}
	if got.Code != project.Code || got.Status != domain.ProjectActive || got.Version != 1 {
		t.Fatalf("reopened project = %#v, want %#v", got, project)
	}
}

func TestSessionLifecycleSupportsTouchRevokeAndExpiry(t *testing.T) {
	store := openTestStore(t)
	seedOrganizations(t, store)
	seedUsers(t, store)
	ctx := context.Background()
	now := fixedTime()

	session := domain.Session{
		ID: "session-1", UserID: "coordinator", TokenHash: []byte("token-hash"),
		ExpiresAt: now.Add(time.Hour), CreatedAt: now, LastSeen: now,
	}
	if err := store.CreateSession(ctx, session); err != nil {
		t.Fatalf("CreateSession() error = %v", err)
	}
	loaded, user, err := store.FindSessionByTokenHash(ctx, session.TokenHash, now.Add(time.Minute))
	if err != nil {
		t.Fatalf("FindSessionByTokenHash() error = %v", err)
	}
	if loaded.ID != session.ID || user.ID != "coordinator" {
		t.Fatalf("loaded session/user = %#v %#v", loaded, user)
	}
	if err := store.TouchSession(ctx, session.ID, now.Add(2*time.Minute)); err != nil {
		t.Fatalf("TouchSession() error = %v", err)
	}
	if err := store.RevokeSession(ctx, session.ID, now.Add(3*time.Minute)); err != nil {
		t.Fatalf("RevokeSession() error = %v", err)
	}
	_, _, err = store.FindSessionByTokenHash(ctx, session.TokenHash, now.Add(4*time.Minute))
	if !apperr.IsCode(err, apperr.CodeUnauthenticated) {
		t.Fatalf("revoked lookup error = %v, want unauthenticated", err)
	}

	expired := domain.Session{
		ID: "session-expired", UserID: "coordinator", TokenHash: []byte("expired-hash"),
		ExpiresAt: now.Add(-time.Second), CreatedAt: now.Add(-time.Hour), LastSeen: now.Add(-time.Hour),
	}
	if err := store.CreateSession(ctx, expired); err != nil {
		t.Fatalf("CreateSession(expired) error = %v", err)
	}
	_, _, err = store.FindSessionByTokenHash(ctx, expired.TokenHash, now)
	if !apperr.IsCode(err, apperr.CodeUnauthenticated) {
		t.Fatalf("expired lookup error = %v, want unauthenticated", err)
	}
}

func TestCreateProjectRollsBackWhenAuditCannotBeWritten(t *testing.T) {
	store := openTestStore(t)
	seedOrganizations(t, store)
	project := domain.Project{
		ID: "rollback-project", Code: "ROLLBACK", OwnerOrganizationID: "robot",
		PartnerOrganizationID: "partner", BeneficiaryID: "beneficiary", Region: "SEA",
		Status: domain.ProjectPlanned, ContractStage: domain.ContractDraft, Version: 1,
		CreatedAt: fixedTime(), UpdatedAt: fixedTime(),
	}
	site := domain.Site{ID: "rollback-site", ProjectID: project.ID, Name: "Rollback Site",
		CountryCode: "TH", Version: 1, UpdatedAt: fixedTime()}
	audit := testAudit("project.create", "project", project.ID)
	audit.OrganizationID = "missing-organization"

	err := store.CreateProject(context.Background(), project, site, audit)
	if err == nil {
		t.Fatal("CreateProject() error = nil, want audit foreign-key failure")
	}
	_, err = store.GetProject(context.Background(), project.ID)
	if !apperr.IsCode(err, apperr.CodeNotFound) {
		t.Fatalf("GetProject() after rollback error = %v, want not found", err)
	}
	var sites int
	if err := store.db.QueryRow(`SELECT COUNT(*) FROM sites WHERE project_id=?`, project.ID).Scan(&sites); err != nil {
		t.Fatalf("count rolled back sites error = %v", err)
	}
	if sites != 0 {
		t.Fatalf("rolled back site count = %d, want 0", sites)
	}
}

func TestProjectOptimisticTransitionAndFilteredPagination(t *testing.T) {
	store := openTestStore(t)
	seedOrganizations(t, store)
	seedUsers(t, store)
	project, _ := seedProject(t, store, domain.ProjectPlanned, domain.ContractDraft, false)
	principal := domain.Principal{UserID: "coordinator", OrganizationID: "robot", Role: domain.RoleCoordinator, Region: "SEA"}

	updated, err := store.TransitionProject(context.Background(), project.ID, 1,
		domain.ProjectActive, domain.ContractMobilizing, testAudit("project.transition", "project", project.ID))
	if err != nil {
		t.Fatalf("TransitionProject() error = %v", err)
	}
	if updated.Version != 2 || updated.Status != domain.ProjectActive || updated.ContractStage != domain.ContractMobilizing {
		t.Fatalf("updated project = %#v", updated)
	}
	_, err = store.TransitionProject(context.Background(), project.ID, 1,
		domain.ProjectOnHold, domain.ContractMobilizing, testAudit("project.stale", "project", project.ID))
	if !apperr.IsCode(err, apperr.CodeConflict) {
		t.Fatalf("stale transition error = %v, want conflict", err)
	}

	items, next, err := store.ListProjects(context.Background(), string(domain.ProjectActive), principal, 1, "")
	if err != nil {
		t.Fatalf("ListProjects() error = %v", err)
	}
	if len(items) != 1 || items[0].ID != project.ID || next != "" {
		t.Fatalf("ListProjects() = %#v next=%q", items, next)
	}
	outside := principal
	outside.Region = "LATAM"
	items, _, err = store.ListProjects(context.Background(), "", outside, 10, "")
	if err != nil {
		t.Fatalf("ListProjects(outside) error = %v", err)
	}
	if len(items) != 0 {
		t.Fatalf("outside region returned %d projects", len(items))
	}
}

func TestArrivalTransactionRollsBackAndThenCommitsAllRelations(t *testing.T) {
	store := openTestStore(t)
	seedOrganizations(t, store)
	seedUsers(t, store)
	project, site := seedProject(t, store, domain.ProjectActive, domain.ContractDelivering, true)
	batch, milestone := seedBatch(t, store, project, site)
	ctx := context.Background()

	advanced, err := store.TransitionBatch(ctx, batch.ID, batch.Version, domain.BatchInTransit,
		testAudit("batch.transit", "device_batch", batch.ID))
	if err != nil {
		t.Fatalf("TransitionBatch(in_transit) error = %v", err)
	}
	advanced, err = store.TransitionBatch(ctx, batch.ID, advanced.Version, domain.BatchCustoms,
		testAudit("batch.customs", "device_batch", batch.ID))
	if err != nil {
		t.Fatalf("TransitionBatch(customs) error = %v", err)
	}

	requestHash := []byte("arrival-request-hash")
	record := repository.ArrivalRecord{
		BatchID: batch.ID, ExpectedVersion: advanced.Version,
		CustomsReference: "CUSTOMS-88", ArrivedAt: fixedTime().Add(time.Hour),
		MilestoneID: "missing-milestone", OrganizationID: "partner",
		IdempotencyKey: "arrival-key", RequestHash: requestHash,
		ReceiptExpiresAt: fixedTime().Add(48 * time.Hour),
		Audit:            testAudit("batch.arrival", "device_batch", batch.ID),
		Job: domain.Job{ID: "arrival-job", ProjectID: project.ID, Kind: "reconcile_arrival",
			Payload:     []byte(`{"batch_id":"batch-1","project_id":"project-1"}`),
			AvailableAt: fixedTime(), CreatedAt: fixedTime(), UpdatedAt: fixedTime()},
	}
	_, err = store.ConfirmArrival(ctx, record)
	if !apperr.IsCode(err, apperr.CodeState) {
		t.Fatalf("ConfirmArrival(missing milestone) error = %v, want invalid state", err)
	}
	afterRollback, err := store.GetBatch(ctx, batch.ID)
	if err != nil {
		t.Fatalf("GetBatch() after rollback error = %v", err)
	}
	if afterRollback.Status != domain.BatchCustoms || afterRollback.Version != advanced.Version || afterRollback.ArrivedAt != nil {
		t.Fatalf("batch leaked after rollback: %#v", afterRollback)
	}
	var jobs, receipts int
	_ = store.db.QueryRow(`SELECT COUNT(*) FROM outbox_jobs`).Scan(&jobs)
	_ = store.db.QueryRow(`SELECT COUNT(*) FROM idempotency_keys`).Scan(&receipts)
	if jobs != 0 || receipts != 0 {
		t.Fatalf("rollback left jobs=%d receipts=%d", jobs, receipts)
	}

	record.MilestoneID = milestone.ID
	arrived, err := store.ConfirmArrival(ctx, record)
	if err != nil {
		t.Fatalf("ConfirmArrival() error = %v", err)
	}
	if arrived.Status != domain.BatchArrived || arrived.Version != advanced.Version+1 || arrived.ArrivedAt == nil {
		t.Fatalf("arrived batch = %#v", arrived)
	}
	var milestoneStatus string
	if err := store.db.QueryRow(`SELECT status FROM milestones WHERE id=?`, milestone.ID).Scan(&milestoneStatus); err != nil {
		t.Fatalf("read milestone status: %v", err)
	}
	if milestoneStatus != string(domain.MilestoneCompleted) {
		t.Fatalf("milestone status = %q", milestoneStatus)
	}
	_ = store.db.QueryRow(`SELECT COUNT(*) FROM outbox_jobs`).Scan(&jobs)
	_ = store.db.QueryRow(`SELECT COUNT(*) FROM idempotency_keys`).Scan(&receipts)
	if jobs != 1 || receipts != 1 {
		t.Fatalf("committed relation counts jobs=%d receipts=%d", jobs, receipts)
	}

	replayed, err := store.ConfirmArrival(ctx, record)
	if err != nil {
		t.Fatalf("ConfirmArrival(replay) error = %v", err)
	}
	if replayed.ID != arrived.ID || replayed.Version != arrived.Version {
		t.Fatalf("replayed batch = %#v, want %#v", replayed, arrived)
	}
	_ = store.db.QueryRow(`SELECT COUNT(*) FROM outbox_jobs`).Scan(&jobs)
	if jobs != 1 {
		t.Fatalf("replay created %d jobs, want 1", jobs)
	}

	conflict := record
	conflict.RequestHash = []byte("different-request")
	_, err = store.ConfirmArrival(ctx, conflict)
	if !apperr.IsCode(err, apperr.CodeConflict) {
		t.Fatalf("ConfirmArrival(conflicting replay) error = %v, want conflict", err)
	}
}

func TestConcurrentInventoryReservationsPreserveCapacity(t *testing.T) {
	store := openTestStore(t)
	seedOrganizations(t, store)
	seedUsers(t, store)
	project, _ := seedProject(t, store, domain.ProjectActive, domain.ContractMobilizing, true)
	item := domain.InventoryItem{
		ID: "inventory-1", OwnerOrganizationID: "robot", Region: "SEA", SKU: "SPARE-ARM",
		TotalQuantity: 5, ReservedQuantity: 0, Version: 1, UpdatedAt: fixedTime(),
	}
	if err := store.CreateInventory(context.Background(), item); err != nil {
		t.Fatalf("CreateInventory() error = %v", err)
	}

	start := make(chan struct{})
	results := make(chan error, 2)
	var group sync.WaitGroup
	for index := 0; index < 2; index++ {
		index := index
		group.Add(1)
		go func() {
			defer group.Done()
			<-start
			reservation := domain.ResourceReservation{
				ID: fmt.Sprintf("reservation-%d", index), ProjectID: project.ID,
				InventoryItemID: item.ID, Quantity: 4, Status: domain.ReservationHeld,
				Version: 1, ExpiresAt: fixedTime().Add(time.Hour), CreatedAt: fixedTime(),
			}
			audit := testAudit(fmt.Sprintf("resource.reserve.%d", index), "reservation", reservation.ID)
			results <- store.ReserveInventory(context.Background(), reservation, 1, audit)
		}()
	}
	close(start)
	group.Wait()
	close(results)

	successes := 0
	for err := range results {
		if err == nil {
			successes++
			continue
		}
		if !apperr.IsCode(err, apperr.CodeCapacity) && !apperr.IsCode(err, apperr.CodeUnavailable) {
			t.Errorf("reservation error = %v, want capacity or transient database contention", err)
		}
	}
	if successes != 1 {
		t.Fatalf("successful reservations = %d, want 1", successes)
	}
	stored, err := store.GetInventory(context.Background(), item.ID)
	if err != nil {
		t.Fatalf("GetInventory() error = %v", err)
	}
	if stored.ReservedQuantity != 4 || stored.Available() != 1 || stored.Version != 2 {
		t.Fatalf("inventory after race = %#v", stored)
	}
}

func TestReleaseReservationRestoresInventoryAtomically(t *testing.T) {
	store := openTestStore(t)
	seedOrganizations(t, store)
	seedUsers(t, store)
	project, _ := seedProject(t, store, domain.ProjectActive, domain.ContractMobilizing, true)
	item := domain.InventoryItem{ID: "inventory-release", OwnerOrganizationID: "robot", Region: "SEA",
		SKU: "SENSOR", TotalQuantity: 9, Version: 1, UpdatedAt: fixedTime()}
	if err := store.CreateInventory(context.Background(), item); err != nil {
		t.Fatalf("CreateInventory() error = %v", err)
	}
	reservation := domain.ResourceReservation{ID: "reservation-release", ProjectID: project.ID,
		InventoryItemID: item.ID, Quantity: 3, Status: domain.ReservationHeld, Version: 1,
		ExpiresAt: fixedTime().Add(time.Hour), CreatedAt: fixedTime()}
	if err := store.ReserveInventory(context.Background(), reservation, 1,
		testAudit("resource.reserve", "reservation", reservation.ID)); err != nil {
		t.Fatalf("ReserveInventory() error = %v", err)
	}
	if err := store.ReleaseReservation(context.Background(), reservation.ID, 1,
		testAudit("resource.release", "reservation", reservation.ID)); err != nil {
		t.Fatalf("ReleaseReservation() error = %v", err)
	}
	stored, err := store.GetInventory(context.Background(), item.ID)
	if err != nil {
		t.Fatalf("GetInventory() error = %v", err)
	}
	if stored.ReservedQuantity != 0 || stored.Available() != 9 || stored.Version != 3 {
		t.Fatalf("inventory after release = %#v", stored)
	}
	if err := store.ReleaseReservation(context.Background(), reservation.ID, 1,
		testAudit("resource.release.again", "reservation", reservation.ID)); !apperr.IsCode(err, apperr.CodeNotFound) {
		t.Fatalf("second ReleaseReservation() error = %v, want not found", err)
	}
}

func TestEngineerAssignmentRejectsOverlappingWindow(t *testing.T) {
	store := openTestStore(t)
	seedOrganizations(t, store)
	seedUsers(t, store)
	project, _ := seedProject(t, store, domain.ProjectActive, domain.ContractDelivering, true)
	first := domain.EngineerAssignment{ID: "assignment-1", ProjectID: project.ID, EngineerID: "engineer",
		Region: "SEA", StartsAt: fixedTime().Add(time.Hour), EndsAt: fixedTime().Add(3 * time.Hour),
		Status: "confirmed", CreatedAt: fixedTime()}
	if err := store.AssignEngineer(context.Background(), first,
		testAudit("engineer.assign", "assignment", first.ID)); err != nil {
		t.Fatalf("AssignEngineer(first) error = %v", err)
	}
	overlap := first
	overlap.ID = "assignment-overlap"
	overlap.StartsAt = fixedTime().Add(2 * time.Hour)
	overlap.EndsAt = fixedTime().Add(4 * time.Hour)
	if err := store.AssignEngineer(context.Background(), overlap,
		testAudit("engineer.assign.overlap", "assignment", overlap.ID)); !apperr.IsCode(err, apperr.CodeConflict) {
		t.Fatalf("AssignEngineer(overlap) error = %v, want conflict", err)
	}
	adjacent := first
	adjacent.ID = "assignment-adjacent"
	adjacent.StartsAt = first.EndsAt
	adjacent.EndsAt = first.EndsAt.Add(time.Hour)
	if err := store.AssignEngineer(context.Background(), adjacent,
		testAudit("engineer.assign.adjacent", "assignment", adjacent.ID)); err != nil {
		t.Fatalf("AssignEngineer(adjacent) error = %v", err)
	}
}

func TestTrainingEnrollmentHonorsCapacityVersionAndUniqueness(t *testing.T) {
	store := openTestStore(t)
	seedOrganizations(t, store)
	seedUsers(t, store)
	project, site := seedProject(t, store, domain.ProjectActive, domain.ContractDelivering, true)
	session := domain.TrainingSession{ID: "training-1", ProjectID: project.ID, SiteID: site.ID,
		TrainerID: "trainer", Capacity: 1, Status: "open", StartsAt: fixedTime().Add(time.Hour), Version: 1}
	if err := store.CreateTraining(context.Background(), session,
		testAudit("training.create", "training", session.ID)); err != nil {
		t.Fatalf("CreateTraining() error = %v", err)
	}
	enrollment := domain.TrainingEnrollment{ID: "enrollment-1", SessionID: session.ID,
		ParticipantID: "participant", Status: "enrolled", CreatedAt: fixedTime()}
	if err := store.Enroll(context.Background(), enrollment, 1,
		testAudit("training.enroll", "enrollment", enrollment.ID)); err != nil {
		t.Fatalf("Enroll() error = %v", err)
	}
	stored, err := store.GetTraining(context.Background(), session.ID)
	if err != nil {
		t.Fatalf("GetTraining() error = %v", err)
	}
	if stored.Enrolled != 1 || stored.SeatsAvailable() != 0 || stored.Version != 2 {
		t.Fatalf("stored training = %#v", stored)
	}
	second := enrollment
	second.ID = "enrollment-2"
	second.ParticipantID = "coordinator"
	if err := store.Enroll(context.Background(), second, 2,
		testAudit("training.enroll.full", "enrollment", second.ID)); !apperr.IsCode(err, apperr.CodeCapacity) {
		t.Fatalf("Enroll(full) error = %v, want capacity", err)
	}

	// A duplicate submission of the same participant must surface a conflict and
	// roll back the seat/version bump atomically, leaving room for a later
	// eligible learner instead of leaking a phantom seat. Use a session with a
	// free seat so the rolled-back duplicate does not also trip the capacity guard.
	spacious := domain.TrainingSession{ID: "training-spacious", ProjectID: project.ID, SiteID: site.ID,
		TrainerID: "trainer", Capacity: 2, Status: "open", StartsAt: fixedTime().Add(time.Hour), Version: 1}
	if err := store.CreateTraining(context.Background(), spacious,
		testAudit("training.create.spacious", "training", spacious.ID)); err != nil {
		t.Fatalf("CreateTraining(spacious) error = %v", err)
	}
	first := domain.TrainingEnrollment{ID: "enrollment-spacious-1", SessionID: spacious.ID,
		ParticipantID: "participant", Status: "enrolled", CreatedAt: fixedTime()}
	if err := store.Enroll(context.Background(), first, 1,
		testAudit("training.enroll.spacious", "enrollment", first.ID)); err != nil {
		t.Fatalf("Enroll(spacious first) error = %v", err)
	}
	before, err := store.GetTraining(context.Background(), spacious.ID)
	if err != nil {
		t.Fatalf("GetTraining(spacious) error = %v", err)
	}
	duplicate := first
	duplicate.ID = "enrollment-spacious-duplicate"
	if err := store.Enroll(context.Background(), duplicate, before.Version,
		testAudit("training.enroll.duplicate", "enrollment", duplicate.ID)); !apperr.IsCode(err, apperr.CodeConflict) {
		t.Fatalf("Enroll(duplicate) error = %v, want conflict", err)
	}
	rolledBack, err := store.GetTraining(context.Background(), spacious.ID)
	if err != nil {
		t.Fatalf("GetTraining(spacious) after duplicate error = %v", err)
	}
	if rolledBack.Enrolled != before.Enrolled || rolledBack.Version != before.Version {
		t.Fatalf("duplicate enrollment leaked seat: enrolled=%d version=%d, want enrolled=%d version=%d",
			rolledBack.Enrolled, rolledBack.Version, before.Enrolled, before.Version)
	}

	// The seat freed by the rolled-back duplicate must accept a distinct learner
	// using the same version the failed attempt observed.
	deferred := first
	deferred.ID = "enrollment-spacious-deferred"
	deferred.ParticipantID = "engineer"
	if err := store.Enroll(context.Background(), deferred, before.Version,
		testAudit("training.enroll.deferred", "enrollment", deferred.ID)); err != nil {
		t.Fatalf("Enroll(deferred) error = %v, want success after rollback", err)
	}
	admitted, err := store.GetTraining(context.Background(), spacious.ID)
	if err != nil {
		t.Fatalf("GetTraining(spacious) after deferred error = %v", err)
	}
	if admitted.Enrolled != before.Enrolled+1 || admitted.Version != before.Version+1 {
		t.Fatalf("deferred enrollment did not advance session: enrolled=%d version=%d, want enrolled=%d version=%d",
			admitted.Enrolled, admitted.Version, before.Enrolled+1, before.Version+1)
	}
}

func TestAcceptanceRequiresOperationalBatchAndCompletesMilestone(t *testing.T) {
	store := openTestStore(t)
	seedOrganizations(t, store)
	seedUsers(t, store)
	project, site := seedProject(t, store, domain.ProjectActive, domain.ContractDelivering, true)
	batch, _ := seedBatch(t, store, project, site)
	ctx := context.Background()
	if _, err := store.db.ExecContext(ctx, `
INSERT INTO milestones(id,project_id,device_batch_id,kind,status,due_at,completed_at,version)
VALUES('milestone-acceptance',?,?,'acceptance','pending',?,NULL,1)`, project.ID, batch.ID, unix(fixedTime().Add(72*time.Hour))); err != nil {
		t.Fatalf("insert acceptance milestone: %v", err)
	}
	acceptance := domain.Acceptance{ID: "acceptance-1", ProjectID: project.ID,
		DeviceBatchID: batch.ID, InspectorID: "inspector-user", Phase: "final",
		Conclusion: domain.AcceptancePassed, EvidenceReference: "evidence://report/1",
		Version: 1, CreatedAt: fixedTime()}
	if err := store.CreateAcceptance(ctx, acceptance,
		testAudit("acceptance.submit.early", "acceptance", acceptance.ID)); !apperr.IsCode(err, apperr.CodeState) {
		t.Fatalf("CreateAcceptance(prepared) error = %v, want state", err)
	}
	if _, err := store.db.ExecContext(ctx, `UPDATE device_batches SET status='operational' WHERE id=?`, batch.ID); err != nil {
		t.Fatalf("set operational batch: %v", err)
	}
	if err := store.CreateAcceptance(ctx, acceptance,
		testAudit("acceptance.submit", "acceptance", acceptance.ID)); err != nil {
		t.Fatalf("CreateAcceptance() error = %v", err)
	}
	items, err := store.ListAcceptances(ctx, project.ID)
	if err != nil {
		t.Fatalf("ListAcceptances() error = %v", err)
	}
	if len(items) != 1 || items[0].Conclusion != domain.AcceptancePassed {
		t.Fatalf("acceptances = %#v", items)
	}
	var status string
	if err := store.db.QueryRow(`SELECT status FROM milestones WHERE id='milestone-acceptance'`).Scan(&status); err != nil {
		t.Fatalf("read acceptance milestone: %v", err)
	}
	if status != "completed" {
		t.Fatalf("acceptance milestone status = %q", status)
	}
}

func TestMaintenanceLifecycleCountsOnlyUnresolvedCases(t *testing.T) {
	store := openTestStore(t)
	seedOrganizations(t, store)
	seedUsers(t, store)
	project, site := seedProject(t, store, domain.ProjectActive, domain.ContractWarranty, true)
	batch, _ := seedBatch(t, store, project, site)
	item := domain.MaintenanceCase{ID: "maintenance-1", ProjectID: project.ID, DeviceBatchID: batch.ID,
		OpenedBy: "coordinator", Severity: "high", Status: "open", Version: 1,
		CreatedAt: fixedTime(), UpdatedAt: fixedTime()}
	if err := store.OpenMaintenance(context.Background(), item,
		testAudit("maintenance.open", "maintenance", item.ID)); err != nil {
		t.Fatalf("OpenMaintenance() error = %v", err)
	}
	count, err := store.CountOpenMaintenance(context.Background(), project.ID)
	if err != nil {
		t.Fatalf("CountOpenMaintenance() error = %v", err)
	}
	if count != 1 {
		t.Fatalf("open maintenance count = %d, want 1", count)
	}
	if err := store.ResolveMaintenance(context.Background(), item.ID, 1, "replaced actuator",
		testAudit("maintenance.resolve", "maintenance", item.ID)); err != nil {
		t.Fatalf("ResolveMaintenance() error = %v", err)
	}
	count, err = store.CountOpenMaintenance(context.Background(), project.ID)
	if err != nil {
		t.Fatalf("CountOpenMaintenance(after resolve) error = %v", err)
	}
	if count != 0 {
		t.Fatalf("open maintenance count after resolve = %d, want 0", count)
	}
	if err := store.ResolveMaintenance(context.Background(), item.ID, 1, "again",
		testAudit("maintenance.resolve.again", "maintenance", item.ID)); !apperr.IsCode(err, apperr.CodeConflict) {
		t.Fatalf("stale ResolveMaintenance() error = %v, want conflict", err)
	}
}

func TestJobLeaseRetryCompletionAndRecoveryAfterLeaseExpiry(t *testing.T) {
	store := openTestStore(t)
	seedOrganizations(t, store)
	seedUsers(t, store)
	project, _ := seedProject(t, store, domain.ProjectActive, domain.ContractDelivering, true)
	job := domain.Job{ID: "job-1", ProjectID: project.ID, Kind: "reconcile_arrival",
		Payload: []byte(`{"batch_id":"batch"}`), Status: "pending", Attempts: 0,
		AvailableAt: fixedTime(), CreatedAt: fixedTime(), UpdatedAt: fixedTime()}
	if err := store.EnqueueJob(context.Background(), job); err != nil {
		t.Fatalf("EnqueueJob() error = %v", err)
	}
	claimed, err := store.ClaimJobs(context.Background(), "worker-a", fixedTime(), time.Minute, 10)
	if err != nil {
		t.Fatalf("ClaimJobs(worker-a) error = %v", err)
	}
	if len(claimed) != 1 || claimed[0].Attempts != 1 || claimed[0].LeaseOwner != "worker-a" {
		t.Fatalf("claimed jobs = %#v", claimed)
	}
	claimedAgain, err := store.ClaimJobs(context.Background(), "worker-b", fixedTime().Add(30*time.Second), time.Minute, 10)
	if err != nil {
		t.Fatalf("ClaimJobs(before expiry) error = %v", err)
	}
	if len(claimedAgain) != 0 {
		t.Fatalf("claimed before lease expiry = %#v", claimedAgain)
	}
	claimedAfterExpiry, err := store.ClaimJobs(context.Background(), "worker-b", fixedTime().Add(2*time.Minute), time.Minute, 10)
	if err != nil {
		t.Fatalf("ClaimJobs(after expiry) error = %v", err)
	}
	if len(claimedAfterExpiry) != 1 || claimedAfterExpiry[0].Attempts != 2 {
		t.Fatalf("recovered jobs = %#v", claimedAfterExpiry)
	}
	retryAt := fixedTime().Add(3 * time.Minute)
	if err := store.RetryJob(context.Background(), job.ID, "worker-b", fixedTime().Add(2*time.Minute), retryAt, "network interrupted", false); err != nil {
		t.Fatalf("RetryJob() error = %v", err)
	}
	claimedTooSoon, err := store.ClaimJobs(context.Background(), "worker-c", retryAt.Add(-time.Second), time.Minute, 10)
	if err != nil {
		t.Fatalf("ClaimJobs(before retry) error = %v", err)
	}
	if len(claimedTooSoon) != 0 {
		t.Fatalf("claimed before retry time = %#v", claimedTooSoon)
	}
	claimedRetry, err := store.ClaimJobs(context.Background(), "worker-c", retryAt, time.Minute, 10)
	if err != nil {
		t.Fatalf("ClaimJobs(retry) error = %v", err)
	}
	if len(claimedRetry) != 1 || claimedRetry[0].Attempts != 3 {
		t.Fatalf("retried jobs = %#v", claimedRetry)
	}
	if err := store.CompleteJob(context.Background(), job.ID, "worker-c", retryAt.Add(time.Second)); err != nil {
		t.Fatalf("CompleteJob() error = %v", err)
	}
	final, err := store.ClaimJobs(context.Background(), "worker-d", retryAt.Add(time.Hour), time.Minute, 10)
	if err != nil {
		t.Fatalf("ClaimJobs(after completion) error = %v", err)
	}
	if len(final) != 0 {
		t.Fatalf("completed job reclaimed = %#v", final)
	}
}

func TestIdempotencyResponsesAreIsolatedAndConflictOnKeyReuse(t *testing.T) {
	store := openTestStore(t)
	seedOrganizations(t, store)
	ctx := context.Background()
	now := fixedTime()
	hash := []byte("request-hash")
	body := []byte(`{"status":"accepted"}`)
	if err := store.SaveIdempotency(ctx, "robot", "POST", "/v1/action", "key-1",
		hash, 201, body, now.Add(time.Hour)); err != nil {
		t.Fatalf("SaveIdempotency() error = %v", err)
	}
	loadedHash, status, loadedBody, found, err := store.LoadIdempotency(ctx, "robot", "POST", "/v1/action", "key-1", now)
	if err != nil {
		t.Fatalf("LoadIdempotency() error = %v", err)
	}
	if !found || status != 201 || !bytes.Equal(loadedHash, hash) || !bytes.Equal(loadedBody, body) {
		t.Fatalf("loaded idempotency = found:%v status:%d hash:%q body:%q", found, status, loadedHash, loadedBody)
	}
	loadedHash[0] = 'X'
	loadedBody[0] = 'X'
	reloadedHash, _, reloadedBody, _, err := store.LoadIdempotency(ctx, "robot", "POST", "/v1/action", "key-1", now)
	if err != nil {
		t.Fatalf("second LoadIdempotency() error = %v", err)
	}
	if bytes.Equal(loadedHash, reloadedHash) || bytes.Equal(loadedBody, reloadedBody) {
		t.Fatal("LoadIdempotency returned storage-backed mutable slices")
	}
	if err := store.SaveIdempotency(ctx, "robot", "POST", "/v1/action", "key-1",
		[]byte("other"), 200, []byte("other"), now.Add(time.Hour)); !apperr.IsCode(err, apperr.CodeConflict) {
		t.Fatalf("duplicate SaveIdempotency() error = %v, want conflict", err)
	}
	_, _, _, found, err = store.LoadIdempotency(ctx, "robot", "POST", "/v1/action", "key-1", now.Add(2*time.Hour))
	if err != nil || found {
		t.Fatalf("expired LoadIdempotency() found=%v error=%v", found, err)
	}
}

func TestCanceledContextsDoNotMutatePersistentState(t *testing.T) {
	store := openTestStore(t)
	seedOrganizations(t, store)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	organization := domain.Organization{ID: "late-org", Name: "Late", Kind: domain.OrganizationLocalPartner,
		Region: "AFRICA", CreatedAt: fixedTime()}
	err := store.CreateOrganization(ctx, organization)
	if err == nil {
		t.Fatal("CreateOrganization(canceled) error = nil")
	}
	var count int
	if scanErr := store.db.QueryRow(`SELECT COUNT(*) FROM organizations WHERE id=?`, organization.ID).Scan(&count); scanErr != nil {
		t.Fatalf("count canceled organization: %v", scanErr)
	}
	if count != 0 {
		t.Fatalf("canceled mutation inserted %d rows", count)
	}
}

func TestMigrationLedgerRejectsUnknownHistory(t *testing.T) {
	store := openTestStore(t)
	_, err := store.db.Exec(`INSERT INTO schema_migrations(name,checksum,applied_at) VALUES('999_unknown.sql','x',?)`, unix(fixedTime()))
	if err != nil {
		t.Fatalf("insert unknown migration: %v", err)
	}
	err = store.Migrate(context.Background())
	if err == nil || !bytes.Contains([]byte(err.Error()), []byte("unknown migration")) {
		t.Fatalf("Migrate() error = %v, want unknown migration rejection", err)
	}
}

func TestDatabaseErrorClassificationPreservesContextAndSentinels(t *testing.T) {
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if err := canceled.Err(); !errors.Is(contextError(err), context.Canceled) {
		t.Fatalf("contextError(canceled) = %v", contextError(err))
	}
	deadline, cancelDeadline := context.WithDeadline(context.Background(), fixedTime().Add(-time.Second))
	defer cancelDeadline()
	if err := deadline.Err(); !errors.Is(contextError(err), context.DeadlineExceeded) {
		t.Fatalf("contextError(deadline) = %v", contextError(err))
	}
	if !apperr.IsCode(classifyDB("query", sql.ErrNoRows), apperr.CodeNotFound) {
		t.Fatalf("sql.ErrNoRows classified as %v", classifyDB("query", sql.ErrNoRows))
	}
}
