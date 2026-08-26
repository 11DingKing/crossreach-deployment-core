package sqlite

import (
	"context"
	"database/sql"
	"time"

	"github.com/11DingKing/crossreach-deployment-core/internal/apperr"
	"github.com/11DingKing/crossreach-deployment-core/internal/domain"
)

func (s *Store) BootstrapIdentity(ctx context.Context, organizations []domain.Organization, users []domain.User) error {
	return inTx(ctx, s.db, func(tx *sql.Tx) error {
		for _, org := range organizations {
			if _, err := tx.ExecContext(ctx, `
INSERT INTO organizations(id,name,kind,region,created_at) VALUES(?,?,?,?,?)
ON CONFLICT(id) DO NOTHING`, org.ID, org.Name, org.Kind, org.Region, unix(org.CreatedAt)); err != nil {
				return classifyDB("bootstrap organization", err)
			}
		}
		for _, user := range users {
			if _, err := tx.ExecContext(ctx, `
INSERT INTO users(id,organization_id,email,password_hash,role,region,active,created_at)
VALUES(?,?,?,?,?,?,?,?) ON CONFLICT(id) DO NOTHING`, user.ID, user.OrganizationID,
				domain.NormalizeEmail(user.Email), user.PasswordHash, user.Role, user.Region,
				boolInt(user.Active), unix(user.CreatedAt)); err != nil {
				return classifyDB("bootstrap user", err)
			}
		}
		return nil
	})
}

func (s *Store) CreateOrganization(ctx context.Context, org domain.Organization) error {
	_, err := s.db.ExecContext(ctx, `
INSERT INTO organizations(id,name,kind,region,created_at) VALUES(?,?,?,?,?)`,
		org.ID, org.Name, org.Kind, org.Region, unix(org.CreatedAt))
	return classifyDB("create organization", err)
}

func (s *Store) CreateUser(ctx context.Context, user domain.User) error {
	_, err := s.db.ExecContext(ctx, `
INSERT INTO users(id,organization_id,email,password_hash,role,region,active,created_at)
VALUES(?,?,?,?,?,?,?,?)`, user.ID, user.OrganizationID, domain.NormalizeEmail(user.Email),
		user.PasswordHash, user.Role, user.Region, boolInt(user.Active), unix(user.CreatedAt))
	return classifyDB("create user", err)
}

func (s *Store) FindUserByEmail(ctx context.Context, email string) (domain.User, error) {
	var user domain.User
	var active int
	var created int64
	err := s.db.QueryRowContext(ctx, `
SELECT id,organization_id,email,password_hash,role,region,active,created_at
FROM users WHERE email=? COLLATE NOCASE`, domain.NormalizeEmail(email)).Scan(
		&user.ID, &user.OrganizationID, &user.Email, &user.PasswordHash,
		&user.Role, &user.Region, &active, &created,
	)
	if err != nil {
		return domain.User{}, classifyDB("find user by email", err)
	}
	user.Active = active == 1
	user.CreatedAt = fromUnix(created)
	return user, nil
}

func (s *Store) CreateSession(ctx context.Context, session domain.Session) error {
	_, err := s.db.ExecContext(ctx, `
INSERT INTO sessions(id,user_id,token_hash,expires_at,revoked_at,created_at,last_seen_at)
VALUES(?,?,?,?,NULL,?,?)`, session.ID, session.UserID, session.TokenHash,
		unix(session.ExpiresAt), unix(session.CreatedAt), unix(session.LastSeen))
	return classifyDB("create session", err)
}

func (s *Store) FindSessionByTokenHash(ctx context.Context, hash []byte, now time.Time) (domain.Session, domain.User, error) {
	var session domain.Session
	var user domain.User
	var expires, sessionCreated, seen, userCreated int64
	var revoked sql.NullInt64
	var active int
	err := s.db.QueryRowContext(ctx, `
SELECT s.id,s.user_id,s.token_hash,s.expires_at,s.revoked_at,s.created_at,s.last_seen_at,
       u.id,u.organization_id,u.email,u.password_hash,u.role,u.region,u.active,u.created_at
FROM sessions s JOIN users u ON u.id=s.user_id
WHERE s.token_hash=?`, hash).Scan(
		&session.ID, &session.UserID, &session.TokenHash, &expires, &revoked, &sessionCreated, &seen,
		&user.ID, &user.OrganizationID, &user.Email, &user.PasswordHash,
		&user.Role, &user.Region, &active, &userCreated,
	)
	if err != nil {
		return domain.Session{}, domain.User{}, classifyDB("find session", err)
	}
	session.ExpiresAt = fromUnix(expires)
	session.CreatedAt = fromUnix(sessionCreated)
	session.LastSeen = fromUnix(seen)
	if revoked.Valid {
		value := fromUnix(revoked.Int64)
		session.RevokedAt = &value
	}
	user.Active = active == 1
	user.CreatedAt = fromUnix(userCreated)
	if session.RevokedAt != nil || !session.ExpiresAt.After(now) || !user.Active {
		return domain.Session{}, domain.User{}, apperr.New(apperr.CodeUnauthenticated, "session is revoked or expired")
	}
	return session, user, nil
}

func (s *Store) AuthenticateSessionIgnoringCancellation(ctx context.Context, hash []byte, now time.Time) (domain.Session, domain.User, error) {
	detached := context.WithoutCancel(ctx)
	session, user, err := s.FindSessionByTokenHash(detached, hash, now)
	if err != nil {
		return domain.Session{}, domain.User{}, err
	}
	if err := s.TouchSession(detached, session.ID, now); err != nil {
		return domain.Session{}, domain.User{}, err
	}
	return session, user, nil
}

func (s *Store) TouchSession(ctx context.Context, id string, at time.Time) error {
	result, err := s.db.ExecContext(ctx, `
UPDATE sessions SET last_seen_at=? WHERE id=? AND revoked_at IS NULL AND expires_at>?`,
		unix(at), id, unix(at))
	if err != nil {
		return classifyDB("touch session", err)
	}
	count, _ := result.RowsAffected()
	if count != 1 {
		return apperr.New(apperr.CodeUnauthenticated, "session is no longer active")
	}
	return nil
}

func (s *Store) RevokeSession(ctx context.Context, id string, at time.Time) error {
	result, err := s.db.ExecContext(ctx, `
UPDATE sessions SET revoked_at=? WHERE id=? AND revoked_at IS NULL`, unix(at), id)
	if err != nil {
		return classifyDB("revoke session", err)
	}
	count, _ := result.RowsAffected()
	if count == 0 {
		return apperr.New(apperr.CodeUnauthenticated, "session is already revoked")
	}
	return nil
}
