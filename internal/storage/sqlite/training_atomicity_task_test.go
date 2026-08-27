package sqlite

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/11DingKing/crossreach-deployment-core/internal/domain"
	trainingservice "github.com/11DingKing/crossreach-deployment-core/internal/training"
)

func TestDuplicateTrainingEnrollmentDoesNotConsumeAnotherSeat(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "training.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	now := time.Date(2026, 8, 27, 8, 0, 0, 0, time.UTC)
	db := store.DB()
	statements := []string{
		`INSERT INTO organizations(id,name,kind,region,created_at) VALUES('owner','Owner','robot_company','AF',1),('beneficiary','Farm','beneficiary','AF',1)`,
		`INSERT INTO users(id,organization_id,email,password_hash,role,region,active,created_at) VALUES('trainer','owner','trainer@example.test',x'01','trainer','AF',1,1),('participant','beneficiary','participant@example.test',x'01','beneficiary_operator','AF',1,1)`,
		`INSERT INTO projects(id,code,owner_organization_id,partner_organization_id,beneficiary_organization_id,region,contract_stage,status,version,created_at,updated_at) VALUES('project','AF-TRAIN','owner','owner','beneficiary','AF','delivering','active',1,1,1)`,
		`INSERT INTO sites(id,project_id,name,country_code,power_ready,network_ready,safety_ready,version,updated_at) VALUES('site','project','Field','KE',1,1,1,1,1)`,
		`INSERT INTO training_sessions(id,project_id,site_id,trainer_user_id,capacity,enrolled,status,starts_at,version) VALUES('session','project','site','trainer',2,1,'open',9999999999999,1)`,
		`INSERT INTO training_enrollments(id,training_session_id,participant_user_id,status,created_at) VALUES('existing','session','participant','enrolled',1)`,
	}
	for _, statement := range statements {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	service := trainingservice.New(store, store, func() time.Time { return now })
	principal := domain.Principal{UserID: "participant", OrganizationID: "beneficiary", Role: domain.RoleBeneficiary, Region: "AF"}
	if _, err := service.Enroll(ctx, principal, "session", "participant", 1); err == nil {
		t.Fatal("Enroll() error = nil, want duplicate participant failure")
	}
	var enrolled int
	var version int64
	if err := db.QueryRowContext(ctx, `SELECT enrolled,version FROM training_sessions WHERE id='session'`).Scan(&enrolled, &version); err != nil {
		t.Fatal(err)
	}
	if enrolled != 1 || version != 1 {
		t.Fatalf("session after failed duplicate enrollment = enrolled %d version %d, want 1 and 1", enrolled, version)
	}
	var count int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM training_enrollments WHERE training_session_id='session'`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("enrollment count = %d, want 1", count)
	}
}
