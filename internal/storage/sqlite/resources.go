package sqlite

import (
	"context"
	"database/sql"
	"time"

	"github.com/11DingKing/crossreach-deployment-core/internal/apperr"
	"github.com/11DingKing/crossreach-deployment-core/internal/domain"
)

func (s *Store) CreateInventory(ctx context.Context, item domain.InventoryItem) error {
	_, err := s.db.ExecContext(ctx, `
INSERT INTO inventory_items(id,owner_organization_id,region,sku,total_quantity,reserved_quantity,version,updated_at)
VALUES(?,?,?,?,?,?,?,?)`, item.ID, item.OwnerOrganizationID, item.Region, item.SKU,
		item.TotalQuantity, item.ReservedQuantity, item.Version, unix(item.UpdatedAt))
	return classifyDB("create inventory item", err)
}

func (s *Store) GetInventory(ctx context.Context, id string) (domain.InventoryItem, error) {
	var item domain.InventoryItem
	var updated int64
	err := s.db.QueryRowContext(ctx, `
SELECT id,owner_organization_id,region,sku,total_quantity,reserved_quantity,version,updated_at
FROM inventory_items WHERE id=?`, id).Scan(&item.ID, &item.OwnerOrganizationID, &item.Region,
		&item.SKU, &item.TotalQuantity, &item.ReservedQuantity, &item.Version, &updated)
	if err != nil {
		return domain.InventoryItem{}, classifyDB("get inventory item", err)
	}
	item.UpdatedAt = fromUnix(updated)
	return item, nil
}

func (s *Store) ReserveInventory(ctx context.Context, reservation domain.ResourceReservation, version int64, audit domain.AuditEvent) error {
	return inTx(ctx, s.db, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `
UPDATE inventory_items
SET reserved_quantity=reserved_quantity+?,version=version+1,updated_at=?
WHERE id=? AND version=? AND total_quantity-reserved_quantity>=?`,
			reservation.Quantity, unix(audit.CreatedAt), reservation.InventoryItemID,
			version, reservation.Quantity)
		if err != nil {
			return classifyDB("reserve inventory quantity", err)
		}
		count, _ := result.RowsAffected()
		if count != 1 {
			return apperr.New(apperr.CodeCapacity, "inventory capacity or version is unavailable")
		}
		_, err = tx.ExecContext(ctx, `
INSERT INTO resource_reservations(id,project_id,inventory_item_id,quantity,status,version,expires_at,created_at)
VALUES(?,?,?,?,?,?,?,?)`, reservation.ID, reservation.ProjectID, reservation.InventoryItemID,
			reservation.Quantity, reservation.Status, reservation.Version,
			unix(reservation.ExpiresAt), unix(reservation.CreatedAt))
		if err != nil {
			return classifyDB("insert resource reservation", err)
		}
		return insertAudit(ctx, tx, audit)
	})
}

func (s *Store) ClaimInventoryCapacity(ctx context.Context, itemID string, quantity int, version int64, at time.Time) error {
	result, err := s.db.ExecContext(ctx, `
UPDATE inventory_items
SET reserved_quantity=reserved_quantity+?,version=version+1,updated_at=?
WHERE id=? AND version=? AND total_quantity-reserved_quantity>=?`,
		quantity, unix(at), itemID, version, quantity)
	if err != nil {
		return classifyDB("claim inventory capacity", err)
	}
	count, _ := result.RowsAffected()
	if count != 1 {
		return apperr.New(apperr.CodeCapacity, "inventory capacity or version is unavailable")
	}
	return nil
}

func (s *Store) CreateResourceReservation(ctx context.Context, reservation domain.ResourceReservation, audit domain.AuditEvent) error {
	return inTx(ctx, s.db, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `
INSERT INTO resource_reservations(id,project_id,inventory_item_id,quantity,status,version,expires_at,created_at)
VALUES(?,?,?,?,?,?,?,?)`, reservation.ID, reservation.ProjectID, reservation.InventoryItemID,
			reservation.Quantity, reservation.Status, reservation.Version,
			unix(reservation.ExpiresAt), unix(reservation.CreatedAt))
		if err != nil {
			return classifyDB("insert resource reservation", err)
		}
		return insertAudit(ctx, tx, audit)
	})
}

func (s *Store) ReleaseReservation(ctx context.Context, id string, version int64, audit domain.AuditEvent) error {
	return inTx(ctx, s.db, func(tx *sql.Tx) error {
		var itemID string
		var quantity int
		err := tx.QueryRowContext(ctx, `
SELECT inventory_item_id,quantity FROM resource_reservations
WHERE id=? AND version=? AND status='held'`, id, version).Scan(&itemID, &quantity)
		if err != nil {
			return classifyDB("load held reservation", err)
		}
		result, err := tx.ExecContext(ctx, `
UPDATE resource_reservations SET status='released',version=version+1 WHERE id=? AND version=?`, id, version)
		if err != nil {
			return classifyDB("release reservation", err)
		}
		count, _ := result.RowsAffected()
		if count != 1 {
			return apperr.New(apperr.CodeConflict, "reservation version changed")
		}
		result, err = tx.ExecContext(ctx, `
UPDATE inventory_items SET reserved_quantity=reserved_quantity-?,version=version+1,updated_at=?
WHERE id=? AND reserved_quantity>=?`, quantity, unix(audit.CreatedAt), itemID, quantity)
		if err != nil {
			return classifyDB("restore released inventory", err)
		}
		count, _ = result.RowsAffected()
		if count != 1 {
			return apperr.New(apperr.CodeState, "inventory reservation invariant is broken")
		}
		return insertAudit(ctx, tx, audit)
	})
}

func (s *Store) AssignEngineer(ctx context.Context, assignment domain.EngineerAssignment, audit domain.AuditEvent) error {
	return inTx(ctx, s.db, func(tx *sql.Tx) error {
		var overlaps int
		err := tx.QueryRowContext(ctx, `
SELECT COUNT(*) FROM engineer_assignments
WHERE engineer_user_id=? AND status IN ('held','confirmed')
  AND starts_at < ? AND ends_at > ?`, assignment.EngineerID,
			unix(assignment.EndsAt), unix(assignment.StartsAt)).Scan(&overlaps)
		if err != nil {
			return classifyDB("check engineer schedule", err)
		}
		if overlaps > 0 {
			return apperr.New(apperr.CodeConflict, "engineer schedule overlaps an existing assignment")
		}
		_, err = tx.ExecContext(ctx, `
INSERT INTO engineer_assignments(id,project_id,engineer_user_id,region,starts_at,ends_at,status,created_at)
VALUES(?,?,?,?,?,?,?,?)`, assignment.ID, assignment.ProjectID, assignment.EngineerID,
			assignment.Region, unix(assignment.StartsAt), unix(assignment.EndsAt),
			assignment.Status, unix(assignment.CreatedAt))
		if err != nil {
			return classifyDB("assign engineer", err)
		}
		return insertAudit(ctx, tx, audit)
	})
}
