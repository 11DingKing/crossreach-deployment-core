package sqlite

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/11DingKing/crossreach-deployment-core/internal/domain"
	resourceservice "github.com/11DingKing/crossreach-deployment-core/internal/resources"
)

func TestReservationAuditFailureDoesNotConsumeInventory(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "inventory.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	db := store.DB()
	for _, statement := range []string{
		`INSERT INTO organizations(id,name,kind,region,created_at) VALUES('owner','Owner','robot_company','SEA',1),('partner','Partner','local_partner','SEA',1),('buyer','Buyer','beneficiary','SEA',1)`,
		`INSERT INTO projects(id,code,owner_organization_id,partner_organization_id,beneficiary_organization_id,region,contract_stage,status,version,created_at,updated_at) VALUES('project','SEA-RES','owner','partner','buyer','SEA','delivering','active',1,1,1)`,
		`INSERT INTO inventory_items(id,owner_organization_id,region,sku,total_quantity,reserved_quantity,version,updated_at) VALUES('inventory','owner','SEA','SPARE-A',5,0,1,1)`,
	} {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Date(2026, 8, 27, 10, 0, 0, 0, time.UTC)
	service := resourceservice.New(store, store, func() time.Time { return now })
	principal := domain.Principal{UserID: "missing-user", OrganizationID: "owner", Role: domain.RoleCoordinator, Region: "SEA"}
	_, err = service.Reserve(ctx, principal, resourceservice.ReserveInput{ProjectID: "project", InventoryItemID: "inventory", Quantity: 2, InventoryVersion: 1, HoldFor: time.Hour})
	if err == nil {
		t.Fatal("Reserve() error = nil, want audit persistence failure")
	}
	item, err := store.GetInventory(ctx, "inventory")
	if err != nil {
		t.Fatal(err)
	}
	if item.ReservedQuantity != 0 || item.Version != 1 {
		t.Fatalf("inventory after failed reservation = reserved %d version %d, want 0 and 1", item.ReservedQuantity, item.Version)
	}
	var count int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM resource_reservations`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("reservation rows after failure = %d, want 0", count)
	}
}
