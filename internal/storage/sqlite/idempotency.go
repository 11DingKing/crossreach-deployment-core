package sqlite

import (
	"context"
	"database/sql"
	"time"

	"github.com/11DingKing/crossreach-deployment-core/internal/apperr"
)

func (s *Store) LoadIdempotency(ctx context.Context, organizationID, method, path, key string, now time.Time) ([]byte, int, []byte, bool, error) {
	var requestHash, body []byte
	var status int
	err := s.db.QueryRowContext(ctx, `
SELECT request_hash,status_code,response_body FROM idempotency_keys
WHERE organization_id=? AND method=? AND path=? AND key=? AND expires_at>?`,
		organizationID, method, path, key, unix(now)).Scan(&requestHash, &status, &body)
	if err == sql.ErrNoRows {
		return nil, 0, nil, false, nil
	}
	if err != nil {
		return nil, 0, nil, false, classifyDB("load idempotency response", err)
	}
	return append([]byte(nil), requestHash...), status, append([]byte(nil), body...), true, nil
}

func (s *Store) SaveIdempotency(ctx context.Context, organizationID, method, path, key string, requestHash []byte, status int, body []byte, expiresAt time.Time) error {
	_, err := s.db.ExecContext(ctx, `
INSERT INTO idempotency_keys(organization_id,method,path,key,request_hash,status_code,response_body,expires_at,created_at)
VALUES(?,?,?,?,?,?,?,?,?)`, organizationID, method, path, key, requestHash, status,
		body, unix(expiresAt), unix(time.Now()))
	if err != nil {
		if apperr.IsCode(classifyDB("save idempotency response", err), apperr.CodeConflict) {
			return apperr.New(apperr.CodeConflict, "idempotency key was completed concurrently")
		}
		return classifyDB("save idempotency response", err)
	}
	return nil
}
