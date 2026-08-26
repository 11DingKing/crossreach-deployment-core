package sqlite

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/11DingKing/crossreach-deployment-core/internal/domain"
)

func TestMaintenanceAuditFailureRollsBackResolution(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "maintenance.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	db := store.DB()
	for _, statement := range []string{
		`INSERT INTO organizations(id,name,kind,region,created_at) VALUES('owner','Owner','robot_company','LATAM',1),('partner','Partner','local_partner','LATAM',1),('buyer','Buyer','beneficiary','LATAM',1)`,
		`INSERT INTO users(id,organization_id,email,password_hash,role,region,active,created_at) VALUES('opener','partner','open@example.test',x'01','local_partner','LATAM',1,1)`,
		`INSERT INTO projects(id,code,owner_organization_id,partner_organization_id,beneficiary_organization_id,region,contract_stage,status,version,created_at,updated_at) VALUES('project','LATAM-MNT','owner','partner','buyer','LATAM','warranty','active',1,1,1)`,
		`INSERT INTO sites(id,project_id,name,country_code,power_ready,network_ready,safety_ready,version,updated_at) VALUES('site','project','Warehouse','BR',1,1,1,1,1)`,
		`INSERT INTO device_batches(id,project_id,site_id,serial_prefix,quantity,status,version,created_at,updated_at) VALUES('batch','project','site','WH',1,'operational',1,1,1)`,
		`INSERT INTO maintenance_cases(id,project_id,device_batch_id,opened_by_user_id,severity,status,resolution,version,created_at,updated_at) VALUES('case','project','batch','opener','high','open','',1,1,1)`,
	} {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	at := time.Date(2026, 8, 27, 14, 0, 0, 0, time.UTC)
	audit := domain.AuditEvent{ID: "audit", OrganizationID: "owner", ActorUserID: "missing-engineer", RequestID: "request", Action: "maintenance.resolve", ObjectType: "maintenance_case", ObjectID: "case", Outcome: "success", Detail: []byte(`{}`), CreatedAt: at}
	if err := store.ResolveMaintenance(ctx, "case", 1, "replaced controller", audit); err == nil {
		t.Fatal("ResolveMaintenance() error = nil, want audit failure")
	}
	var status, resolution string
	var version int64
	if err := db.QueryRowContext(ctx, `SELECT status,resolution,version FROM maintenance_cases WHERE id='case'`).Scan(&status, &resolution, &version); err != nil {
		t.Fatal(err)
	}
	if status != "open" || resolution != "" || version != 1 {
		t.Fatalf("case after failed resolution = status %s resolution %q version %d, want open empty version 1", status, resolution, version)
	}
}
