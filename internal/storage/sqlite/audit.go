package sqlite

import (
	"context"
	"database/sql"

	"github.com/11DingKing/crossreach-deployment-core/internal/domain"
)

type executor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func insertAudit(ctx context.Context, exec executor, event domain.AuditEvent) error {
	_, err := exec.ExecContext(ctx, `
INSERT INTO audit_events(id,organization_id,actor_user_id,request_id,action,object_type,object_id,outcome,detail,created_at)
VALUES(?,?,?,?,?,?,?,?,?,?)`, event.ID, event.OrganizationID, nullable(event.ActorUserID),
		event.RequestID, event.Action, event.ObjectType, event.ObjectID, event.Outcome,
		event.Detail, unix(event.CreatedAt))
	return classifyDB("insert audit event", err)
}

func nullable(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func (s *Store) ListAuditEvents(ctx context.Context, objectType, objectID string, limit int) ([]domain.AuditEvent, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT id,organization_id,COALESCE(actor_user_id,''),request_id,action,object_type,object_id,outcome,detail,created_at
FROM audit_events WHERE object_type=? AND object_id=? ORDER BY created_at DESC LIMIT ?`,
		objectType, objectID, limit)
	if err != nil {
		return nil, classifyDB("list audit events", err)
	}
	defer rows.Close()
	var events []domain.AuditEvent
	for rows.Next() {
		var event domain.AuditEvent
		var created int64
		if err := rows.Scan(&event.ID, &event.OrganizationID, &event.ActorUserID,
			&event.RequestID, &event.Action, &event.ObjectType, &event.ObjectID,
			&event.Outcome, &event.Detail, &created); err != nil {
			return nil, classifyDB("scan audit event", err)
		}
		event.CreatedAt = fromUnix(created)
		events = append(events, event)
	}
	return events, classifyDB("iterate audit events", rows.Err())
}
