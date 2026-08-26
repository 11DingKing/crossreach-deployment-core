package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"time"

	acceptancesvc "github.com/11DingKing/crossreach-deployment-core/internal/acceptance"
	"github.com/11DingKing/crossreach-deployment-core/internal/config"
	deliverysvc "github.com/11DingKing/crossreach-deployment-core/internal/delivery"
	"github.com/11DingKing/crossreach-deployment-core/internal/domain"
	"github.com/11DingKing/crossreach-deployment-core/internal/httpapi"
	"github.com/11DingKing/crossreach-deployment-core/internal/identity"
	maintenancesvc "github.com/11DingKing/crossreach-deployment-core/internal/maintenance"
	projectsvc "github.com/11DingKing/crossreach-deployment-core/internal/projects"
	resourcesvc "github.com/11DingKing/crossreach-deployment-core/internal/resources"
	"github.com/11DingKing/crossreach-deployment-core/internal/storage/sqlite"
	trainingsvc "github.com/11DingKing/crossreach-deployment-core/internal/training"
	"github.com/11DingKing/crossreach-deployment-core/internal/worker"
)

type App struct {
	store  *sqlite.Store
	server *http.Server
	worker *worker.Worker
	logger *slog.Logger
}

func Build(ctx context.Context, cfg config.Config, logger *slog.Logger) (*App, error) {
	if logger == nil {
		logger = slog.New(slog.NewJSONHandler(os.Stdout, nil))
	}
	store, err := sqlite.Open(ctx, cfg.DatabasePath)
	if err != nil {
		return nil, err
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = store.Close()
		}
	}()
	if err := identity.Bootstrap(ctx, store, cfg.BootstrapEmail, cfg.BootstrapPassword, time.Now().UTC()); err != nil {
		return nil, fmt.Errorf("bootstrap identity: %w", err)
	}
	identityService := identity.New(store, cfg.SessionTTL, time.Now)
	projectService := projectsvc.New(store, time.Now)
	deliveryService := deliverysvc.New(store, store, time.Now)
	resourceService := resourcesvc.New(store, store, time.Now)
	trainingService := trainingsvc.New(store, store, time.Now)
	acceptanceService := acceptancesvc.New(store, store, store, time.Now)
	maintenanceService := maintenancesvc.New(store, store, store, time.Now)
	api := httpapi.New(httpapi.Dependencies{
		Identity: identityService, Projects: projectService, Delivery: deliveryService,
		Resources: resourceService, Training: trainingService, Acceptance: acceptanceService,
		Maintenance: maintenanceService, Readiness: store, Logger: logger,
	})
	owner, err := domain.NewID("worker")
	if err != nil {
		return nil, err
	}
	background := worker.New(store, worker.Config{Owner: owner, Poll: cfg.WorkerPoll,
		Lease: cfg.WorkerLease, MaxAttempts: cfg.WorkerAttempts, BatchSize: 8},
		worker.DefaultHandlers(store, store), logger, time.Now)
	server := &http.Server{
		Addr: cfg.HTTPAddr, Handler: api.Handler(),
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 20 * time.Second,
		WriteTimeout: 30 * time.Second, IdleTimeout: 90 * time.Second,
	}
	cleanup = false
	return &App{store: store, server: server, worker: background, logger: logger}, nil
}

func (a *App) Run(ctx context.Context) error {
	errorsCh := make(chan error, 2)
	go func() {
		a.logger.Info("HTTP server starting", "address", a.server.Addr)
		if err := a.server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errorsCh <- fmt.Errorf("serve HTTP: %w", err)
			return
		}
		errorsCh <- nil
	}()
	go func() {
		if err := a.worker.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
			errorsCh <- fmt.Errorf("run worker: %w", err)
			return
		}
		errorsCh <- nil
	}()
	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := a.server.Shutdown(shutdownCtx); err != nil {
			return fmt.Errorf("shutdown HTTP server: %w", err)
		}
		return nil
	case err := <-errorsCh:
		return err
	}
}

func (a *App) Close() error { return a.store.Close() }
