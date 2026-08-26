package sqlite

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/11DingKing/crossreach-deployment-core/internal/delivery"
	"github.com/11DingKing/crossreach-deployment-core/internal/domain"
)

func TestFirstArrivalReceiptCannotShortCircuitStateTransition(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "arrival.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	db := store.DB()
	for _, statement := range []string{
		`INSERT INTO organizations(id,name,kind,region,created_at) VALUES('owner','Owner','robot_company','SEA',1),('partner','Partner','local_partner','SEA',1),('buyer','Buyer','beneficiary','SEA',1)`,
		`INSERT INTO users(id,organization_id,email,password_hash,role,region,active,created_at) VALUES('partner-user','partner','partner@example.test',x'01','local_partner','SEA',1,1)`,
		`INSERT INTO projects(id,code,owner_organization_id,partner_organization_id,beneficiary_organization_id,region,contract_stage,status,version,created_at,updated_at) VALUES('project','SEA-ARR','owner','partner','buyer','SEA','delivering','active',1,1,1)`,
		`INSERT INTO sites(id,project_id,name,country_code,power_ready,network_ready,safety_ready,version,updated_at) VALUES('site','project','Plant','VN',1,1,1,1,1)`,
		`INSERT INTO device_batches(id,project_id,site_id,serial_prefix,quantity,status,version,created_at,updated_at) VALUES('batch','project','site','BOT',2,'customs',1,1,1)`,
		`INSERT INTO milestones(id,project_id,device_batch_id,kind,status,due_at,version) VALUES('milestone','project','batch','arrival','pending',9999999999999,1)`,
	} {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Date(2026, 8, 27, 11, 0, 0, 0, time.UTC)
	service := delivery.New(store, store, func() time.Time { return now })
	principal := domain.Principal{UserID: "partner-user", OrganizationID: "partner", Role: domain.RolePartner, Region: "SEA"}
	batch, err := service.ConfirmArrival(ctx, principal, delivery.ConfirmArrivalInput{BatchID: "batch", ExpectedVersion: 1, MilestoneID: "milestone", CustomsReference: "VN-CLEAR-9", IdempotencyKey: "receipt-1"})
	if err != nil {
		t.Fatalf("ConfirmArrival() error = %v", err)
	}
	if batch.Status != domain.BatchArrived {
		t.Fatalf("ConfirmArrival() status = %s, want arrived", batch.Status)
	}
	stored, err := store.GetBatch(ctx, "batch")
	if err != nil {
		t.Fatal(err)
	}
	if stored.Status != domain.BatchArrived || stored.Version != 2 {
		t.Fatalf("stored batch = status %s version %d, want arrived version 2", stored.Status, stored.Version)
	}
	var milestone string
	if err := db.QueryRowContext(ctx, `SELECT status FROM milestones WHERE id='milestone'`).Scan(&milestone); err != nil {
		t.Fatal(err)
	}
	if milestone != "completed" {
		t.Fatalf("arrival milestone = %s, want completed", milestone)
	}
}
