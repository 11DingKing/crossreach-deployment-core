package worker

import (
	"context"
	"errors"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	"github.com/11DingKing/crossreach-deployment-core/internal/domain"
)

type cancelAfterClaimRepository struct {
	cancel    context.CancelFunc
	completed atomic.Bool
	retried   atomic.Bool
}

func (r *cancelAfterClaimRepository) EnqueueJob(context.Context, domain.Job) error { return nil }
func (r *cancelAfterClaimRepository) ClaimJobs(_ context.Context, _ string, now time.Time, _ time.Duration, _ int) ([]domain.Job, error) {
	r.cancel()
	return []domain.Job{{ID: "job", Kind: "reconcile", Status: "running", Attempts: 1, AvailableAt: now}}, nil
}
func (r *cancelAfterClaimRepository) CompleteJob(ctx context.Context, _, _ string, _ time.Time) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	r.completed.Store(true)
	return nil
}
func (r *cancelAfterClaimRepository) RetryJob(ctx context.Context, _, _ string, _, _ time.Time, _ string, _ bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	r.retried.Store(true)
	return nil
}

func TestCancellationAfterClaimPreventsHandlerSideEffects(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	repo := &cancelAfterClaimRepository{cancel: cancel}
	var handled atomic.Int32
	handler := func(ctx context.Context, _ domain.Job) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		handled.Add(1)
		return nil
	}
	now := time.Date(2026, 8, 27, 13, 0, 0, 0, time.UTC)
	worker := New(repo, Config{Owner: "worker", Poll: time.Second, Lease: time.Minute, MaxAttempts: 3, BatchSize: 1}, map[string]Handler{"reconcile": handler}, slog.Default(), func() time.Time { return now })
	_, err := worker.RunOnce(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("RunOnce() error = %v, want context canceled", err)
	}
	if handled.Load() != 0 {
		t.Fatalf("handler side effects after cancellation = %d, want 0", handled.Load())
	}
	if repo.completed.Load() || repo.retried.Load() {
		t.Fatalf("job finalized after cancellation: completed=%v retried=%v", repo.completed.Load(), repo.retried.Load())
	}
}
