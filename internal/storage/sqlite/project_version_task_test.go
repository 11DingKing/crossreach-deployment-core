package sqlite

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/11DingKing/crossreach-deployment-core/internal/domain"
	projectservice "github.com/11DingKing/crossreach-deployment-core/internal/projects"
)

func TestStaleProjectTransitionCannotOverwriteNewerContractState(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "project.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	db := store.DB()
	for _, statement := range []string{
		`INSERT INTO organizations(id,name,kind,region,created_at) VALUES('owner','Owner','robot_company','LATAM',1),('partner','Partner','local_partner','LATAM',1),('buyer','Buyer','beneficiary','LATAM',1)`,
		`INSERT INTO users(id,organization_id,email,password_hash,role,region,active,created_at) VALUES('coordinator','owner','coord@example.test',x'01','robot_company_coordinator','LATAM',1,1)`,
		`INSERT INTO projects(id,code,owner_organization_id,partner_organization_id,beneficiary_organization_id,region,contract_stage,status,version,created_at,updated_at) VALUES('project','LATAM-STALE','owner','partner','buyer','LATAM','draft','planned',2,1,1)`,
	} {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	service := projectservice.New(store, func() time.Time { return time.Date(2026, 8, 27, 9, 0, 0, 0, time.UTC) })
	principal := domain.Principal{UserID: "coordinator", OrganizationID: "owner", Role: domain.RoleCoordinator, Region: "LATAM"}
	if _, err := service.Transition(ctx, principal, "project", 1, domain.ProjectActive, domain.ContractMobilizing); err == nil {
		t.Fatal("Transition() error = nil for stale version, want conflict")
	}
	project, err := store.GetProject(ctx, "project")
	if err != nil {
		t.Fatal(err)
	}
	if project.Version != 2 || project.Status != domain.ProjectPlanned || project.ContractStage != domain.ContractDraft {
		t.Fatalf("project after stale transition = version %d status %s stage %s, want unchanged version 2 planned draft", project.Version, project.Status, project.ContractStage)
	}
}
