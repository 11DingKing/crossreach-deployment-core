package sqlite

import (
	"context"
	"database/sql"

	"github.com/11DingKing/crossreach-deployment-core/internal/apperr"
	"github.com/11DingKing/crossreach-deployment-core/internal/domain"
)

func (s *Store) CreateTraining(ctx context.Context, session domain.TrainingSession, audit domain.AuditEvent) error {
	return inTx(ctx, s.db, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `
INSERT INTO training_sessions(id,project_id,site_id,trainer_user_id,capacity,enrolled,status,starts_at,version)
VALUES(?,?,?,?,?,?,?,?,?)`, session.ID, session.ProjectID, session.SiteID, session.TrainerID,
			session.Capacity, session.Enrolled, session.Status, unix(session.StartsAt), session.Version)
		if err != nil {
			return classifyDB("create training session", err)
		}
		return insertAudit(ctx, tx, audit)
	})
}

func (s *Store) GetTraining(ctx context.Context, id string) (domain.TrainingSession, error) {
	var session domain.TrainingSession
	var starts int64
	err := s.db.QueryRowContext(ctx, `
SELECT id,project_id,site_id,trainer_user_id,capacity,enrolled,status,starts_at,version
FROM training_sessions WHERE id=?`, id).Scan(&session.ID, &session.ProjectID, &session.SiteID,
		&session.TrainerID, &session.Capacity, &session.Enrolled, &session.Status, &starts, &session.Version)
	if err != nil {
		return domain.TrainingSession{}, classifyDB("get training session", err)
	}
	session.StartsAt = fromUnix(starts)
	return session, nil
}

// Enroll preserves the repository's atomic storage operation for direct
// callers. The service currently bypasses it through the split methods below.
func (s *Store) Enroll(ctx context.Context, enrollment domain.TrainingEnrollment, version int64, audit domain.AuditEvent) error {
	return inTx(ctx, s.db, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `
UPDATE training_sessions SET enrolled=enrolled+1,version=version+1
WHERE id=? AND version=? AND status='open' AND enrolled<capacity`, enrollment.SessionID, version)
		if err != nil {
			return classifyDB("claim training seat", err)
		}
		count, _ := result.RowsAffected()
		if count != 1 {
			return apperr.New(apperr.CodeCapacity, "training capacity or version is unavailable")
		}
		_, err = tx.ExecContext(ctx, `
INSERT INTO training_enrollments(id,training_session_id,participant_user_id,status,created_at)
VALUES(?,?,?,?,?)`, enrollment.ID, enrollment.SessionID, enrollment.ParticipantID,
			enrollment.Status, unix(enrollment.CreatedAt))
		if err != nil {
			return classifyDB("create training enrollment", err)
		}
		return insertAudit(ctx, tx, audit)
	})
}

func (s *Store) ClaimTrainingSeat(ctx context.Context, sessionID string, version int64) error {
	result, err := s.db.ExecContext(ctx, `
UPDATE training_sessions SET enrolled=enrolled+1,version=version+1
WHERE id=? AND version=? AND status='open' AND enrolled<capacity`, sessionID, version)
	if err != nil {
		return classifyDB("claim training seat", err)
	}
	count, _ := result.RowsAffected()
	if count != 1 {
		return apperr.New(apperr.CodeCapacity, "training capacity or version is unavailable")
	}
	return nil
}

func (s *Store) CreateTrainingEnrollment(ctx context.Context, enrollment domain.TrainingEnrollment, audit domain.AuditEvent) error {
	return inTx(ctx, s.db, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `
INSERT INTO training_enrollments(id,training_session_id,participant_user_id,status,created_at)
VALUES(?,?,?,?,?)`, enrollment.ID, enrollment.SessionID, enrollment.ParticipantID,
			enrollment.Status, unix(enrollment.CreatedAt))
		if err != nil {
			return classifyDB("create training enrollment", err)
		}
		return insertAudit(ctx, tx, audit)
	})
}
