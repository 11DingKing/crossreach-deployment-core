package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	HTTPAddr          string
	DatabasePath      string
	SessionTTL        time.Duration
	WorkerPoll        time.Duration
	WorkerLease       time.Duration
	WorkerAttempts    int
	BootstrapEmail    string
	BootstrapPassword string
}

func Load() (Config, error) {
	cfg := Config{
		HTTPAddr:          env("CROSSREACH_HTTP_ADDR", ":8080"),
		DatabasePath:      env("CROSSREACH_DATABASE_PATH", "./crossreach.db"),
		BootstrapEmail:    env("CROSSREACH_BOOTSTRAP_EMAIL", "coordinator@example.test"),
		BootstrapPassword: env("CROSSREACH_BOOTSTRAP_PASSWORD", "change-this-password"),
	}
	var err error
	if cfg.SessionTTL, err = duration("CROSSREACH_SESSION_TTL", 12*time.Hour); err != nil {
		return Config{}, err
	}
	if cfg.WorkerPoll, err = duration("CROSSREACH_WORKER_POLL", 500*time.Millisecond); err != nil {
		return Config{}, err
	}
	if cfg.WorkerLease, err = duration("CROSSREACH_WORKER_LEASE", 30*time.Second); err != nil {
		return Config{}, err
	}
	if cfg.WorkerAttempts, err = integer("CROSSREACH_WORKER_ATTEMPTS", 5); err != nil {
		return Config{}, err
	}
	if strings.TrimSpace(cfg.DatabasePath) == "" {
		return Config{}, fmt.Errorf("CROSSREACH_DATABASE_PATH cannot be empty")
	}
	if cfg.WorkerAttempts < 1 || cfg.WorkerAttempts > 20 {
		return Config{}, fmt.Errorf("CROSSREACH_WORKER_ATTEMPTS must be between 1 and 20")
	}
	return cfg, nil
}

func env(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}

func duration(key string, fallback time.Duration) (time.Duration, error) {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback, nil
	}
	value, err := time.ParseDuration(raw)
	if err != nil || value <= 0 {
		return 0, fmt.Errorf("%s must be a positive duration: %w", key, err)
	}
	return value, nil
}

func integer(key string, fallback int) (int, error) {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("%s must be an integer: %w", key, err)
	}
	return value, nil
}
