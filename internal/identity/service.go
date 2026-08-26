package identity

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/11DingKing/crossreach-deployment-core/internal/apperr"
	"github.com/11DingKing/crossreach-deployment-core/internal/domain"
	"github.com/11DingKing/crossreach-deployment-core/internal/repository"
)

type Clock func() time.Time

type Service struct {
	repo repository.Identity
	ttl  time.Duration
	now  Clock
}

type LoginResult struct {
	Token     string
	ExpiresAt time.Time
	Principal domain.Principal
}

func New(repo repository.Identity, ttl time.Duration, now Clock) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{repo: repo, ttl: ttl, now: now}
}

func (s *Service) Login(ctx context.Context, email, password string) (LoginResult, error) {
	if err := ctx.Err(); err != nil {
		return LoginResult{}, err
	}
	if domain.NormalizeEmail(email) == "" || password == "" {
		return LoginResult{}, apperr.New(apperr.CodeInvalid, "email and password are required")
	}
	user, err := s.repo.FindUserByEmail(ctx, email)
	if err != nil {
		if apperr.IsCode(err, apperr.CodeNotFound) {
			return LoginResult{}, apperr.New(apperr.CodeUnauthenticated, "invalid credentials")
		}
		return LoginResult{}, err
	}
	if !user.Active || bcrypt.CompareHashAndPassword(user.PasswordHash, []byte(password)) != nil {
		return LoginResult{}, apperr.New(apperr.CodeUnauthenticated, "invalid credentials")
	}
	token, hash, err := newToken()
	if err != nil {
		return LoginResult{}, apperr.Wrap(apperr.CodeInternal, "generate session token", err)
	}
	id, err := domain.NewID("ses")
	if err != nil {
		return LoginResult{}, apperr.Wrap(apperr.CodeInternal, "generate session id", err)
	}
	now := s.now().UTC()
	session := domain.Session{
		ID: id, UserID: user.ID, TokenHash: hash,
		ExpiresAt: now.Add(s.ttl), CreatedAt: now, LastSeen: now,
	}
	if err := s.repo.CreateSession(ctx, session); err != nil {
		return LoginResult{}, err
	}
	return LoginResult{
		Token: token, ExpiresAt: session.ExpiresAt,
		Principal: domain.Principal{UserID: user.ID, OrganizationID: user.OrganizationID,
			Role: user.Role, Region: user.Region, SessionID: session.ID},
	}, nil
}

func (s *Service) Authenticate(ctx context.Context, token string) (domain.Principal, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return domain.Principal{}, apperr.New(apperr.CodeUnauthenticated, "missing bearer token")
	}
	hash := sha256.Sum256([]byte(token))
	now := s.now().UTC()
	session, user, err := s.repo.FindSessionByTokenHash(ctx, hash[:], now)
	if err != nil {
		return domain.Principal{}, err
	}
	if err := s.repo.TouchSession(ctx, session.ID, now); err != nil {
		return domain.Principal{}, err
	}
	return domain.Principal{UserID: user.ID, OrganizationID: user.OrganizationID,
		Role: user.Role, Region: user.Region, SessionID: session.ID}, nil
}

func (s *Service) Logout(ctx context.Context, principal domain.Principal) error {
	if principal.SessionID == "" {
		return apperr.New(apperr.CodeUnauthenticated, "session is missing")
	}
	return s.repo.RevokeSession(ctx, principal.SessionID, s.now().UTC())
}

func HashPassword(password string) ([]byte, error) {
	if len(password) < 12 {
		return nil, apperr.New(apperr.CodeInvalid, "password must contain at least 12 characters")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return nil, apperr.Wrap(apperr.CodeInternal, "hash password", err)
	}
	return hash, nil
}

func newToken() (string, []byte, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", nil, err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	hash := sha256.Sum256([]byte(token))
	return token, hash[:], nil
}

func IsAuthenticationError(err error) bool {
	return errors.Is(err, context.Canceled) || apperr.IsCode(err, apperr.CodeUnauthenticated)
}
