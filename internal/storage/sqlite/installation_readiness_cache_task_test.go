package sqlite

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/11DingKing/crossreach-deployment-core/internal/delivery"
	"github.com/11DingKing/crossreach-deployment-core/internal/domain"
)

func TestInstallationRechecksSiteAfterReadinessChanges(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "install.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	db := store.DB()
	for _, statement := range []string{
		`INSERT INTO organizations(id,name,kind,region,created_at) VALUES('owner','Owner','robot_company','SEA',1),('partner','Partner','local_partner','SEA',1),('buyer','Buyer','beneficiary','SEA',1)`,
		`INSERT INTO users(id,organization_id,email,password_hash,role,region,active,created_at) VALUES('engineer','owner','eng@example.test',x'01','field_engineer','SEA',1,1)`,
		`INSERT INTO projects(id,code,owner_organization_id,partner_organization_id,beneficiary_organization_id,region,contract_stage,status,version,created_at,updated_at) VALUES('project','SEA-INSTALL','owner','partner','buyer','SEA','delivering','active',1,1,1)`,
		`INSERT INTO sites(id,project_id,name,country_code,power_ready,network_ready,safety_ready,version,updated_at) VALUES('site','project','Factory','TH',1,1,1,1,1)`,
		`INSERT INTO device_batches(id,project_id,site_id,serial_prefix,quantity,status,version,created_at,updated_at) VALUES('batch-1','project','site','A',1,'arrived',1,1,1),('batch-2','project','site','B',1,'arrived',1,1,1)`,
	} {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Date(2026, 8, 27, 15, 0, 0, 0, time.UTC)
	service := delivery.New(store, store, func() time.Time { return now })
	principal := domain.Principal{UserID: "engineer", OrganizationID: "owner", Role: domain.RoleEngineer, Region: "SEA"}
	if _, err := service.BeginInstallation(ctx, principal, "batch-1", 1); err != nil {
		t.Fatalf("first BeginInstallation() error = %v", err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE sites SET network_ready=0,version=version+1 WHERE id='site'`); err != nil {
		t.Fatal(err)
	}
	if _, err := service.BeginInstallation(ctx, principal, "batch-2", 1); err == nil {
		t.Fatal("second BeginInstallation() error = nil after network became unavailable")
	}
	batch, err := store.GetBatch(ctx, "batch-2")
	if err != nil {
		t.Fatal(err)
	}
	if batch.Status != domain.BatchArrived || batch.Version != 1 {
		t.Fatalf("second batch after readiness loss = status %s version %d, want arrived version 1", batch.Status, batch.Version)
	}
}
