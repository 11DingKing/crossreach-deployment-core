package worker

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/11DingKing/crossreach-deployment-core/internal/domain"
)

type retryCall struct {
	id        string
	owner     string
	at        time.Time
	next      time.Time
	message   string
	permanent bool
}

type fakeJobRepository struct {
	mu          sync.Mutex
	jobs        []domain.Job
	claimErr    error
	completeErr error
	retryErr    error
	claimedBy   string
	completed   []string
	retries     []retryCall
}

func (r *fakeJobRepository) EnqueueJob(_ context.Context, job domain.Job) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.jobs = append(r.jobs, job)
	return nil
}

func (r *fakeJobRepository) ClaimJobs(_ context.Context, owner string, now time.Time, lease time.Duration, limit int) ([]domain.Job, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.claimErr != nil {
		return nil, r.claimErr
	}
	r.claimedBy = owner
	if limit > len(r.jobs) {
		limit = len(r.jobs)
	}
	claimed := append([]domain.Job(nil), r.jobs[:limit]...)
	r.jobs = append([]domain.Job(nil), r.jobs[limit:]...)
	leaseUntil := now.Add(lease)
	for index := range claimed {
		claimed[index].Status = "running"
		claimed[index].LeaseOwner = owner
		claimed[index].LeaseUntil = &leaseUntil
		claimed[index].Attempts++
	}
	return claimed, nil
}

func (r *fakeJobRepository) CompleteJob(_ context.Context, id, owner string, _ time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.completeErr != nil {
		return r.completeErr
	}
	r.completed = append(r.completed, id+"@"+owner)
	return nil
}

func (r *fakeJobRepository) RetryJob(_ context.Context, id, owner string, at, next time.Time, message string, permanent bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.retryErr != nil {
		return r.retryErr
	}
	r.retries = append(r.retries, retryCall{id: id, owner: owner, at: at, next: next,
		message: message, permanent: permanent})
	return nil
}

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestRunOnceCompletesEverySuccessfulClaim(t *testing.T) {
	now := time.Date(2026, 8, 26, 10, 0, 0, 0, time.UTC)
	repo := &fakeJobRepository{jobs: []domain.Job{
		{ID: "job-1", Kind: "first", Attempts: 0},
		{ID: "job-2", Kind: "second", Attempts: 1},
	}}
	var handledMu sync.Mutex
	handled := map[string]int{}
	handler := func(_ context.Context, job domain.Job) error {
		handledMu.Lock()
		defer handledMu.Unlock()
		handled[job.ID]++
		return nil
	}
	worker := New(repo, Config{Owner: "worker-a", Poll: time.Second, Lease: time.Minute,
		MaxAttempts: 5, BatchSize: 10}, map[string]Handler{"first": handler, "second": handler}, testLogger(),
		func() time.Time { return now })

	count, err := worker.RunOnce(context.Background())
	if err != nil {
		t.Fatalf("RunOnce() error = %v", err)
	}
	if count != 2 {
		t.Fatalf("RunOnce() count = %d, want 2", count)
	}
	if handled["job-1"] != 1 || handled["job-2"] != 1 {
		t.Fatalf("handled jobs = %#v", handled)
	}
	if repo.claimedBy != "worker-a" {
		t.Fatalf("claimedBy = %q", repo.claimedBy)
	}
	if len(repo.completed) != 2 || len(repo.retries) != 0 {
		t.Fatalf("completed=%#v retries=%#v", repo.completed, repo.retries)
	}
}

func TestRunOnceSchedulesRetryWithExponentialBackoff(t *testing.T) {
	now := time.Date(2026, 8, 26, 10, 0, 0, 0, time.UTC)
	repo := &fakeJobRepository{jobs: []domain.Job{{ID: "job-retry", Kind: "unstable", Attempts: 2}}}
	worker := New(repo, Config{Owner: "worker-b", Poll: time.Second, Lease: time.Minute,
		MaxAttempts: 5, BatchSize: 1}, map[string]Handler{
		"unstable": func(context.Context, domain.Job) error { return errors.New("remote receipt unavailable") },
	}, testLogger(), func() time.Time { return now })
	count, err := worker.RunOnce(context.Background())
	if err != nil {
		t.Fatalf("RunOnce() error = %v", err)
	}
	if count != 1 || len(repo.completed) != 0 || len(repo.retries) != 1 {
		t.Fatalf("count=%d completed=%#v retries=%#v", count, repo.completed, repo.retries)
	}
	retry := repo.retries[0]
	if retry.id != "job-retry" || retry.owner != "worker-b" || retry.permanent {
		t.Fatalf("retry metadata = %#v", retry)
	}
	if retry.message != "remote receipt unavailable" {
		t.Fatalf("retry message = %q", retry.message)
	}
	if got := retry.next.Sub(retry.at); got != 4*time.Second {
		t.Fatalf("retry delay = %v, want 4s for third attempt", got)
	}
}

func TestRunOnceMarksLastAttemptPermanent(t *testing.T) {
	now := time.Date(2026, 8, 26, 10, 0, 0, 0, time.UTC)
	repo := &fakeJobRepository{jobs: []domain.Job{{ID: "job-final", Kind: "always-fail", Attempts: 2}}}
	worker := New(repo, Config{Owner: "worker-c", Poll: time.Second, Lease: time.Minute,
		MaxAttempts: 3, BatchSize: 1}, map[string]Handler{
		"always-fail": func(context.Context, domain.Job) error { return errors.New("permanent validation error") },
	}, testLogger(), func() time.Time { return now })
	count, err := worker.RunOnce(context.Background())
	if err != nil {
		t.Fatalf("RunOnce() error = %v", err)
	}
	if count != 1 || len(repo.retries) != 1 || !repo.retries[0].permanent {
		t.Fatalf("permanent retry result count=%d retries=%#v", count, repo.retries)
	}
}

func TestRunOnceTreatsMissingHandlerAsPermanentAfterLimit(t *testing.T) {
	now := time.Date(2026, 8, 26, 10, 0, 0, 0, time.UTC)
	repo := &fakeJobRepository{jobs: []domain.Job{{ID: "job-unknown", Kind: "unknown", Attempts: 0}}}
	worker := New(repo, Config{Owner: "worker-d", Poll: time.Second, Lease: time.Minute,
		MaxAttempts: 1, BatchSize: 1}, nil, testLogger(), func() time.Time { return now })
	count, err := worker.RunOnce(context.Background())
	if err != nil {
		t.Fatalf("RunOnce() error = %v", err)
	}
	if count != 1 || len(repo.retries) != 1 {
		t.Fatalf("count=%d retries=%#v", count, repo.retries)
	}
	if !repo.retries[0].permanent || repo.retries[0].message != `no handler for job kind "unknown"` {
		t.Fatalf("missing-handler retry = %#v", repo.retries[0])
	}
}

func TestRunOnceReturnsClaimAndPersistenceErrors(t *testing.T) {
	wantClaim := errors.New("claim failed")
	claimRepo := &fakeJobRepository{claimErr: wantClaim}
	worker := New(claimRepo, Config{Owner: "worker", Lease: time.Minute, BatchSize: 1}, nil, testLogger(), time.Now)
	count, err := worker.RunOnce(context.Background())
	if count != 0 || !errors.Is(err, wantClaim) {
		t.Fatalf("RunOnce(claim error) = %d, %v", count, err)
	}

	wantComplete := errors.New("complete failed")
	completeRepo := &fakeJobRepository{jobs: []domain.Job{{ID: "job", Kind: "ok"}}, completeErr: wantComplete}
	worker = New(completeRepo, Config{Owner: "worker", Lease: time.Minute, MaxAttempts: 3, BatchSize: 1},
		map[string]Handler{"ok": func(context.Context, domain.Job) error { return nil }}, testLogger(), time.Now)
	count, err = worker.RunOnce(context.Background())
	if count != 1 || !errors.Is(err, wantComplete) {
		t.Fatalf("RunOnce(complete error) = %d, %v", count, err)
	}

	wantRetry := errors.New("retry failed")
	retryRepo := &fakeJobRepository{jobs: []domain.Job{{ID: "job", Kind: "fail"}}, retryErr: wantRetry}
	worker = New(retryRepo, Config{Owner: "worker", Lease: time.Minute, MaxAttempts: 3, BatchSize: 1},
		map[string]Handler{"fail": func(context.Context, domain.Job) error { return errors.New("handler") }}, testLogger(), time.Now)
	count, err = worker.RunOnce(context.Background())
	if count != 1 || !errors.Is(err, wantRetry) {
		t.Fatalf("RunOnce(retry error) = %d, %v", count, err)
	}
}

func TestRunOnceHonorsCancellationBeforeClaim(t *testing.T) {
	repo := &fakeJobRepository{jobs: []domain.Job{{ID: "job", Kind: "ok"}}}
	worker := New(repo, Config{Owner: "worker", Lease: time.Minute, MaxAttempts: 3, BatchSize: 1},
		map[string]Handler{"ok": func(context.Context, domain.Job) error { return nil }}, testLogger(), time.Now)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	count, err := worker.RunOnce(ctx)
	if count != 0 || !errors.Is(err, context.Canceled) {
		t.Fatalf("RunOnce(canceled) = %d, %v", count, err)
	}
	if repo.claimedBy != "" {
		t.Fatalf("canceled worker claimed jobs as %q", repo.claimedBy)
	}
}

func TestRunStopsWhenContextIsCanceled(t *testing.T) {
	repo := &fakeJobRepository{}
	worker := New(repo, Config{Owner: "worker-loop", Poll: time.Millisecond, Lease: time.Minute,
		MaxAttempts: 3, BatchSize: 1}, nil, testLogger(), time.Now)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- worker.Run(ctx) }()
	time.Sleep(5 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Run() error = %v, want context canceled", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Run() did not stop after cancellation")
	}
}

func TestRunRejectsIncompleteConfiguration(t *testing.T) {
	tests := []Config{
		{Owner: "", Poll: time.Second, Lease: time.Minute, MaxAttempts: 3},
		{Owner: "worker", Poll: 0, Lease: time.Minute, MaxAttempts: 3},
		{Owner: "worker", Poll: time.Second, Lease: 0, MaxAttempts: 3},
		{Owner: "worker", Poll: time.Second, Lease: time.Minute, MaxAttempts: 0},
	}
	for _, cfg := range tests {
		worker := New(&fakeJobRepository{}, cfg, nil, testLogger(), time.Now)
		if err := worker.Run(context.Background()); err == nil {
			t.Fatalf("Run(%#v) error = nil", cfg)
		}
	}
}

func TestBackoffCapsAtEightDoublings(t *testing.T) {
	tests := []struct {
		attempt int
		want    time.Duration
	}{
		{attempt: -1, want: time.Second},
		{attempt: 0, want: time.Second},
		{attempt: 1, want: time.Second},
		{attempt: 2, want: 2 * time.Second},
		{attempt: 3, want: 4 * time.Second},
		{attempt: 8, want: 128 * time.Second},
		{attempt: 9, want: 128 * time.Second},
		{attempt: 100, want: 128 * time.Second},
	}
	for _, test := range tests {
		if got := backoff(test.attempt); got != test.want {
			t.Errorf("backoff(%d) = %v, want %v", test.attempt, got, test.want)
		}
	}
}

func TestNewCopiesHandlerRegistry(t *testing.T) {
	repo := &fakeJobRepository{}
	registry := map[string]Handler{"ok": func(context.Context, domain.Job) error { return nil }}
	worker := New(repo, Config{Owner: "worker", Poll: time.Second, Lease: time.Minute,
		MaxAttempts: 3}, registry, testLogger(), time.Now)
	delete(registry, "ok")
	if _, exists := worker.handlers["ok"]; !exists {
		t.Fatal("worker handler registry changed after caller mutation")
	}
}
