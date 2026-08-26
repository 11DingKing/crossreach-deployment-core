package sqlite

import (
	"context"
	"database/sql"
	"time"

	"github.com/11DingKing/crossreach-deployment-core/internal/apperr"
	"github.com/11DingKing/crossreach-deployment-core/internal/domain"
)

func (s *Store) EnqueueJob(ctx context.Context, job domain.Job) error {
	_, err := s.db.ExecContext(ctx, `
INSERT INTO outbox_jobs(id,project_id,kind,payload,status,attempts,available_at,lease_owner,lease_until,last_error,created_at,updated_at)
VALUES(?,?,?,?,?,?,?,NULL,NULL,NULL,?,?)`, job.ID, nullable(job.ProjectID), job.Kind,
		job.Payload, job.Status, job.Attempts, unix(job.AvailableAt), unix(job.CreatedAt), unix(job.UpdatedAt))
	return classifyDB("enqueue job", err)
}

func (s *Store) ClaimJobs(ctx context.Context, owner string, now time.Time, lease time.Duration, limit int) ([]domain.Job, error) {
	if limit <= 0 || limit > 100 {
		limit = 10
	}
	var jobs []domain.Job
	err := inTx(ctx, s.db, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `
SELECT id,COALESCE(project_id,''),kind,payload,status,attempts,available_at,created_at,updated_at
FROM outbox_jobs
WHERE ((status IN ('pending','retry') AND available_at<=? AND (lease_until IS NULL OR lease_until<=?))
    OR (status='running' AND lease_until<=?))
ORDER BY available_at,id LIMIT ?`, unix(now), unix(now), unix(now), limit)
		if err != nil {
			return classifyDB("select claimable jobs", err)
		}
		for rows.Next() {
			var job domain.Job
			var available, created, updated int64
			if err := rows.Scan(&job.ID, &job.ProjectID, &job.Kind, &job.Payload, &job.Status,
				&job.Attempts, &available, &created, &updated); err != nil {
				rows.Close()
				return classifyDB("scan claimable job", err)
			}
			job.AvailableAt, job.CreatedAt, job.UpdatedAt = fromUnix(available), fromUnix(created), fromUnix(updated)
			jobs = append(jobs, job)
		}
		if err := rows.Close(); err != nil {
			return classifyDB("close claimable jobs", err)
		}
		leaseUntil := now.Add(lease)
		for index := range jobs {
			result, err := tx.ExecContext(ctx, `
UPDATE outbox_jobs SET status='running',lease_owner=?,lease_until=?,attempts=attempts+1,updated_at=?
WHERE id=? AND ((status IN ('pending','retry') AND (lease_until IS NULL OR lease_until<=?))
    OR (status='running' AND lease_until<=?))`,
				owner, unix(leaseUntil), unix(now), jobs[index].ID, unix(now), unix(now))
			if err != nil {
				return classifyDB("lease job", err)
			}
			count, _ := result.RowsAffected()
			if count != 1 {
				return apperr.New(apperr.CodeConflict, "job was claimed concurrently")
			}
			jobs[index].Status = "running"
			jobs[index].LeaseOwner = owner
			jobs[index].LeaseUntil = &leaseUntil
			jobs[index].Attempts++
		}
		return nil
	})
	return jobs, err
}

func (s *Store) CompleteJob(ctx context.Context, id, owner string, at time.Time) error {
	result, err := s.db.ExecContext(ctx, `
UPDATE outbox_jobs SET status='completed',lease_owner=NULL,lease_until=NULL,last_error=NULL,updated_at=?
WHERE id=? AND status='running' AND lease_owner=?`, unix(at), id, owner)
	if err != nil {
		return classifyDB("complete job", err)
	}
	count, _ := result.RowsAffected()
	if count != 1 {
		return apperr.New(apperr.CodeConflict, "job lease is no longer owned")
	}
	return nil
}

func (s *Store) RetryJob(ctx context.Context, id, owner string, at, next time.Time, message string, permanent bool) error {
	status := "retry"
	if permanent {
		status = "failed"
	}
	result, err := s.db.ExecContext(ctx, `
UPDATE outbox_jobs SET status=?,available_at=?,lease_owner=NULL,lease_until=NULL,last_error=?,updated_at=?
WHERE id=? AND status='running' AND lease_owner=?`, status, unix(next), message, unix(at), id, owner)
	if err != nil {
		return classifyDB("retry job", err)
	}
	count, _ := result.RowsAffected()
	if count != 1 {
		return apperr.New(apperr.CodeConflict, "job lease is no longer owned")
	}
	return nil
}
