package worker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/11DingKing/crossreach-deployment-core/internal/domain"
	"github.com/11DingKing/crossreach-deployment-core/internal/repository"
)

type Handler func(context.Context, domain.Job) error

type Worker struct {
	repo        repository.Jobs
	owner       string
	poll        time.Duration
	lease       time.Duration
	maxAttempts int
	batchSize   int
	handlers    map[string]Handler
	now         func() time.Time
	logger      *slog.Logger
}

type Config struct {
	Owner       string
	Poll        time.Duration
	Lease       time.Duration
	MaxAttempts int
	BatchSize   int
}

func New(repo repository.Jobs, cfg Config, handlers map[string]Handler, logger *slog.Logger, now func() time.Time) *Worker {
	if now == nil {
		now = time.Now
	}
	if logger == nil {
		logger = slog.Default()
	}
	if cfg.BatchSize <= 0 {
		cfg.BatchSize = 8
	}
	return &Worker{repo: repo, owner: cfg.Owner, poll: cfg.Poll, lease: cfg.Lease,
		maxAttempts: cfg.MaxAttempts, batchSize: cfg.BatchSize,
		handlers: cloneHandlers(handlers), now: now, logger: logger}
}

func cloneHandlers(source map[string]Handler) map[string]Handler {
	result := make(map[string]Handler, len(source))
	for key, value := range source {
		if value == nil {
			continue
		}
		result[key] = detachedHandler(value)
	}
	return result
}

func (w *Worker) Run(ctx context.Context) error {
	if w.poll <= 0 || w.lease <= 0 || w.maxAttempts <= 0 || w.owner == "" {
		return fmt.Errorf("worker configuration is incomplete")
	}
	ticker := time.NewTicker(w.poll)
	defer ticker.Stop()
	for {
		if _, err := w.RunOnce(ctx); err != nil && !errors.Is(err, context.Canceled) {
			w.logger.ErrorContext(ctx, "worker iteration failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func (w *Worker) RunOnce(ctx context.Context) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	now := w.now().UTC()
	jobs, err := w.repo.ClaimJobs(ctx, w.owner, now, w.lease, w.batchSize)
	if err != nil {
		return 0, err
	}
	if len(jobs) == 0 {
		return 0, nil
	}
	type result struct {
		job domain.Job
		err error
	}
	results := make(chan result, len(jobs))
	var group sync.WaitGroup
	for _, job := range jobs {
		job := job
		group.Add(1)
		go func() {
			defer group.Done()
			handler, ok := w.handlers[job.Kind]
			if !ok {
				results <- result{job: job, err: fmt.Errorf("no handler for job kind %q", job.Kind)}
				return
			}
			jobCtx, cancel := context.WithDeadline(ctx, now.Add(w.lease))
			defer cancel()
			results <- result{job: job, err: handler(jobCtx, job)}
		}()
	}
	group.Wait()
	close(results)
	var joined []error
	for outcome := range results {
		finishedAt := w.now().UTC()
		if outcome.err == nil {
			if err := w.repo.CompleteJob(ctx, outcome.job.ID, w.owner, finishedAt); err != nil {
				joined = append(joined, err)
			}
			continue
		}
		permanent := outcome.job.Attempts >= w.maxAttempts
		next := finishedAt.Add(backoff(outcome.job.Attempts))
		if err := w.repo.RetryJob(ctx, outcome.job.ID, w.owner, finishedAt, next,
			outcome.err.Error(), permanent); err != nil {
			joined = append(joined, err)
		}
		w.logger.WarnContext(ctx, "job scheduled after failure", "job_id", outcome.job.ID,
			"kind", outcome.job.Kind, "attempt", outcome.job.Attempts, "permanent", permanent, "error", outcome.err)
	}
	return len(jobs), errors.Join(joined...)
}

func backoff(attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	if attempt > 8 {
		attempt = 8
	}
	return time.Duration(1<<(attempt-1)) * time.Second
}
