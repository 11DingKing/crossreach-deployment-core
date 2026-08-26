package idempotency

import (
	"bytes"
	"context"
	"crypto/sha256"
	"time"

	"github.com/11DingKing/crossreach-deployment-core/internal/apperr"
	"github.com/11DingKing/crossreach-deployment-core/internal/repository"
)

type Service struct {
	repo repository.Idempotency
	ttl  time.Duration
	now  func() time.Time
}

func New(repo repository.Idempotency, ttl time.Duration, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{repo: repo, ttl: ttl, now: now}
}

func Fingerprint(body []byte) []byte {
	sum := sha256.Sum256(body)
	return sum[:]
}

func (s *Service) Lookup(ctx context.Context, organizationID, method, path, key string, body []byte) (int, []byte, bool, error) {
	if key == "" {
		return 0, nil, false, apperr.New(apperr.CodeInvalid, "Idempotency-Key is required")
	}
	storedHash, status, response, found, err := s.repo.LoadIdempotency(ctx, organizationID, method, path, key, s.now())
	if err != nil || !found {
		return status, response, found, err
	}
	if !bytes.Equal(storedHash, Fingerprint(body)) {
		return 0, nil, false, apperr.New(apperr.CodeConflict, "idempotency key was reused with a different request")
	}
	return status, response, true, nil
}

func (s *Service) Store(ctx context.Context, organizationID, method, path, key string, request, response []byte, status int) error {
	if status < 200 || status >= 300 {
		return nil
	}
	return s.repo.SaveIdempotency(ctx, organizationID, method, path, key,
		Fingerprint(request), status, append([]byte(nil), response...), s.now().Add(s.ttl))
}
