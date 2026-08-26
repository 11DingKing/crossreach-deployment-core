package sqlite

import (
	"bytes"
	"context"
	"database/sql"

	"github.com/11DingKing/crossreach-deployment-core/internal/apperr"
	"github.com/11DingKing/crossreach-deployment-core/internal/domain"
	"github.com/11DingKing/crossreach-deployment-core/internal/repository"
)

func (s *Store) CreateBatch(ctx context.Context, batch domain.DeviceBatch, milestone domain.Milestone, audit domain.AuditEvent) error {
	return inTx(ctx, s.db, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `
INSERT INTO device_batches(id,project_id,site_id,serial_prefix,quantity,status,customs_reference,arrived_at,version,created_at,updated_at)
VALUES(?,?,?,?,?,?,NULL,NULL,?,?,?)`, batch.ID, batch.ProjectID, batch.SiteID,
			batch.SerialPrefix, batch.Quantity, batch.Status, batch.Version,
			unix(batch.CreatedAt), unix(batch.UpdatedAt))
		if err != nil {
			return classifyDB("insert device batch", err)
		}
		_, err = tx.ExecContext(ctx, `
INSERT INTO milestones(id,project_id,device_batch_id,kind,status,due_at,completed_at,version)
VALUES(?,?,?,?,?,?,NULL,?)`, milestone.ID, milestone.ProjectID, milestone.DeviceBatchID,
			milestone.Kind, milestone.Status, unix(milestone.DueAt), milestone.Version)
		if err != nil {
			return classifyDB("insert delivery milestone", err)
		}
		return insertAudit(ctx, tx, audit)
	})
}

func (s *Store) GetBatch(ctx context.Context, id string) (domain.DeviceBatch, error) {
	return scanBatch(s.db.QueryRowContext(ctx, `
SELECT id,project_id,site_id,serial_prefix,quantity,status,COALESCE(customs_reference,''),arrived_at,version,created_at,updated_at
FROM device_batches WHERE id=?`, id))
}

func (s *Store) TransitionBatch(ctx context.Context, id string, version int64, status domain.BatchStatus, audit domain.AuditEvent) (domain.DeviceBatch, error) {
	err := inTx(ctx, s.db, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `
UPDATE device_batches SET status=?,version=version+1,updated_at=? WHERE id=? AND version=?`,
			status, unix(audit.CreatedAt), id, version)
		if err != nil {
			return classifyDB("transition device batch", err)
		}
		count, _ := result.RowsAffected()
		if count != 1 {
			return apperr.New(apperr.CodeConflict, "batch version changed")
		}
		return insertAudit(ctx, tx, audit)
	})
	if err != nil {
		return domain.DeviceBatch{}, err
	}
	return s.GetBatch(ctx, id)
}

func scanBatch(row *sql.Row) (domain.DeviceBatch, error) {
	var batch domain.DeviceBatch
	var arrived sql.NullInt64
	var created, updated int64
	if err := row.Scan(&batch.ID, &batch.ProjectID, &batch.SiteID, &batch.SerialPrefix,
		&batch.Quantity, &batch.Status, &batch.CustomsReference, &arrived,
		&batch.Version, &created, &updated); err != nil {
		return domain.DeviceBatch{}, classifyDB("scan device batch", err)
	}
	batch.CreatedAt, batch.UpdatedAt = fromUnix(created), fromUnix(updated)
	if arrived.Valid {
		value := fromUnix(arrived.Int64)
		batch.ArrivedAt = &value
	}
	return batch, nil
}

func (s *Store) ConfirmArrival(ctx context.Context, record repository.ArrivalRecord) (domain.DeviceBatch, error) {
	var batch domain.DeviceBatch
	err := inTx(ctx, s.db, func(tx *sql.Tx) error {
		var storedHash, storedBody []byte
		err := tx.QueryRowContext(ctx, `
SELECT request_hash,response_body FROM idempotency_keys
WHERE organization_id=? AND method='POST' AND path='/v1/deliveries/arrivals' AND key=? AND expires_at>?`,
			record.OrganizationID, record.IdempotencyKey, unix(record.ArrivedAt)).Scan(&storedHash, &storedBody)
		if err == nil {
			if !bytes.Equal(storedHash, record.RequestHash) {
				return apperr.New(apperr.CodeConflict, "arrival idempotency key was reused with another payload")
			}
			var scanErr error
			batch, scanErr = scanBatch(tx.QueryRowContext(ctx, `
SELECT id,project_id,site_id,serial_prefix,quantity,status,COALESCE(customs_reference,''),arrived_at,version,created_at,updated_at
FROM device_batches WHERE id=?`, string(storedBody)))
			return scanErr
		}
		if err != sql.ErrNoRows {
			return classifyDB("load arrival idempotency receipt", err)
		}
		result, err := tx.ExecContext(ctx, `
UPDATE device_batches
SET status='arrived',customs_reference=?,arrived_at=?,version=version+1,updated_at=?
WHERE id=? AND version=? AND status='customs'`, record.CustomsReference, unix(record.ArrivedAt),
			unix(record.ArrivedAt), record.BatchID, record.ExpectedVersion)
		if err != nil {
			return classifyDB("confirm batch arrival", err)
		}
		count, _ := result.RowsAffected()
		if count != 1 {
			return apperr.New(apperr.CodeConflict, "batch is not in customs state or version changed")
		}
		result, err = tx.ExecContext(ctx, `
UPDATE milestones SET status='completed',completed_at=?,version=version+1
WHERE id=? AND device_batch_id=? AND kind='arrival' AND status IN ('pending','ready')`,
			unix(record.ArrivedAt), record.MilestoneID, record.BatchID)
		if err != nil {
			return classifyDB("complete arrival milestone", err)
		}
		count, _ = result.RowsAffected()
		if count != 1 {
			return apperr.New(apperr.CodeState, "arrival milestone is unavailable")
		}
		if err := insertAudit(ctx, tx, record.Audit); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
INSERT INTO outbox_jobs(id,project_id,kind,payload,status,attempts,available_at,lease_owner,lease_until,last_error,created_at,updated_at)
VALUES(?,?,?,?, 'pending',0,?,NULL,NULL,NULL,?,?)`, record.Job.ID, record.Job.ProjectID,
			record.Job.Kind, record.Job.Payload, unix(record.Job.AvailableAt),
			unix(record.Job.CreatedAt), unix(record.Job.UpdatedAt)); err != nil {
			return classifyDB("enqueue arrival reconciliation", err)
		}
		if _, err := tx.ExecContext(ctx, `
INSERT INTO idempotency_keys(organization_id,method,path,key,request_hash,status_code,response_body,expires_at,created_at)
VALUES(?,'POST','/v1/deliveries/arrivals',?,?,200,?,?,?)`, record.OrganizationID,
			record.IdempotencyKey, record.RequestHash, []byte(record.BatchID),
			unix(record.ReceiptExpiresAt), unix(record.ArrivedAt)); err != nil {
			return classifyDB("store arrival idempotency receipt", err)
		}
		var scanErr error
		batch, scanErr = scanBatch(tx.QueryRowContext(ctx, `
SELECT id,project_id,site_id,serial_prefix,quantity,status,COALESCE(customs_reference,''),arrived_at,version,created_at,updated_at
FROM device_batches WHERE id=?`, record.BatchID))
		return scanErr
	})
	return batch, err
}

func (s *Store) SaveArrivalReceipt(ctx context.Context, record repository.ArrivalRecord) error {
	_, err := s.db.ExecContext(ctx, `
INSERT INTO idempotency_keys(organization_id,method,path,key,request_hash,status_code,response_body,expires_at,created_at)
VALUES(?,'POST','/v1/deliveries/arrivals',?,?,200,?,?,?)`, record.OrganizationID,
		record.IdempotencyKey, record.RequestHash, []byte(record.BatchID),
		unix(record.ReceiptExpiresAt), unix(record.ArrivedAt))
	return classifyDB("pre-store arrival idempotency receipt", err)
}

func (s *Store) BeginInstallation(ctx context.Context, id string, version int64, audit domain.AuditEvent) (domain.DeviceBatch, error) {
	err := inTx(ctx, s.db, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `
UPDATE device_batches SET status='installing',version=version+1,updated_at=?
WHERE id=? AND version=? AND status='arrived'`, unix(audit.CreatedAt), id, version)
		if err != nil {
			return classifyDB("begin batch installation", err)
		}
		count, _ := result.RowsAffected()
		if count != 1 {
			return apperr.New(apperr.CodeConflict, "batch cannot begin installation")
		}
		return insertAudit(ctx, tx, audit)
	})
	if err != nil {
		return domain.DeviceBatch{}, err
	}
	return s.GetBatch(ctx, id)
}
