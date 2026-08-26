package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/11DingKing/crossreach-deployment-core/internal/bootstrap"
	"github.com/11DingKing/crossreach-deployment-core/internal/config"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	cfg, err := config.Load()
	if err != nil {
		logger.Error("configuration rejected", "error", err)
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	app, err := bootstrap.Build(ctx, cfg, logger)
	if err != nil {
		logger.Error("application bootstrap failed", "error", err)
		os.Exit(1)
	}
	defer func() {
		if err := app.Close(); err != nil {
			logger.Error("database close failed", "error", err)
		}
	}()
	if err := app.Run(ctx); err != nil {
		logger.Error("application stopped unexpectedly", "error", err)
		os.Exit(1)
	}
	logger.Info("application stopped cleanly")
}
