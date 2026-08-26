package sqlite

import (
	"context"
	"database/sql"

	"github.com/11DingKing/crossreach-deployment-core/internal/apperr"
	"github.com/11DingKing/crossreach-deployment-core/internal/domain"
)

func (s *Store) CreateAcceptance(ctx context.Context, acceptance domain.Acceptance, audit domain.AuditEvent) error {
	return inTx(ctx, s.db, func(tx *sql.Tx) error {
		var batchStatus domain.BatchStatus
		err := tx.QueryRowContext(ctx, `SELECT status FROM device_batches WHERE id=? AND project_id=?`,
			acceptance.DeviceBatchID, acceptance.ProjectID).Scan(&batchStatus)
		if err != nil {
			return classifyDB("load acceptance batch", err)
		}
		if batchStatus != domain.BatchOperational {
			return apperr.New(apperr.CodeState, "only operational batches can be accepted")
		}
		_, err = tx.ExecContext(ctx, `
INSERT INTO acceptances(id,project_id,device_batch_id,inspector_user_id,phase,conclusion,evidence_reference,version,created_at)
VALUES(?,?,?,?,?,?,?,?,?)`, acceptance.ID, acceptance.ProjectID, acceptance.DeviceBatchID,
			acceptance.InspectorID, acceptance.Phase, acceptance.Conclusion,
			acceptance.EvidenceReference, acceptance.Version, unix(acceptance.CreatedAt))
		if err != nil {
			return classifyDB("create acceptance", err)
		}
		if acceptance.Conclusion == domain.AcceptancePassed && acceptance.Phase == "final" {
			_, err = tx.ExecContext(ctx, `
UPDATE milestones SET status='completed',completed_at=?,version=version+1
WHERE project_id=? AND device_batch_id=? AND kind='acceptance' AND status!='completed'`,
				unix(acceptance.CreatedAt), acceptance.ProjectID, acceptance.DeviceBatchID)
			if err != nil {
				return classifyDB("complete acceptance milestone", err)
			}
		}
		return insertAudit(ctx, tx, audit)
	})
}

func (s *Store) ListAcceptances(ctx context.Context, projectID string) ([]domain.Acceptance, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT id,project_id,device_batch_id,inspector_user_id,phase,conclusion,evidence_reference,version,created_at
FROM acceptances WHERE project_id=? ORDER BY created_at,phase`, projectID)
	if err != nil {
		return nil, classifyDB("list acceptances", err)
	}
	defer rows.Close()
	var results []domain.Acceptance
	for rows.Next() {
		var item domain.Acceptance
		var created int64
		if err := rows.Scan(&item.ID, &item.ProjectID, &item.DeviceBatchID, &item.InspectorID,
			&item.Phase, &item.Conclusion, &item.EvidenceReference, &item.Version, &created); err != nil {
			return nil, classifyDB("scan acceptance", err)
		}
		item.CreatedAt = fromUnix(created)
		results = append(results, item)
	}
	return results, classifyDB("iterate acceptances", rows.Err())
}

func (s *Store) OpenMaintenance(ctx context.Context, item domain.MaintenanceCase, audit domain.AuditEvent) error {
	return inTx(ctx, s.db, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `
INSERT INTO maintenance_cases(id,project_id,device_batch_id,opened_by_user_id,severity,status,resolution,version,created_at,updated_at)
VALUES(?,?,?,?,?,?,'',?,?,?)`, item.ID, item.ProjectID, item.DeviceBatchID, item.OpenedBy,
			item.Severity, item.Status, item.Version, unix(item.CreatedAt), unix(item.UpdatedAt))
		if err != nil {
			return classifyDB("open maintenance case", err)
		}
		return insertAudit(ctx, tx, audit)
	})
}

func (s *Store) ResolveMaintenance(ctx context.Context, id string, version int64, resolution string, audit domain.AuditEvent) error {
	return inTx(ctx, s.db, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `
UPDATE maintenance_cases SET status='resolved',resolution=?,version=version+1,updated_at=?
WHERE id=? AND version=? AND status IN ('open','investigating')`, resolution, unix(audit.CreatedAt), id, version)
		if err != nil {
			return classifyDB("resolve maintenance case", err)
		}
		count, _ := result.RowsAffected()
		if count != 1 {
			return apperr.New(apperr.CodeConflict, "maintenance case version or state changed")
		}
		return insertAudit(ctx, tx, audit)
	})
}

func (s *Store) CountOpenMaintenance(ctx context.Context, projectID string) (int, error) {
	var count int
	err := s.db.QueryRowContext(ctx, `
SELECT COUNT(*) FROM maintenance_cases WHERE project_id=? AND status IN ('open','investigating')`, projectID).Scan(&count)
	if err != nil {
		return 0, classifyDB("count open maintenance", err)
	}
	return count, nil
}
