package config

import (
	"strings"
	"testing"
	"time"
)

func TestLoadUsesProductionSafeDefaults(t *testing.T) {
	keys := []string{
		"CROSSREACH_HTTP_ADDR", "CROSSREACH_DATABASE_PATH", "CROSSREACH_SESSION_TTL",
		"CROSSREACH_WORKER_POLL", "CROSSREACH_WORKER_LEASE", "CROSSREACH_WORKER_ATTEMPTS",
		"CROSSREACH_BOOTSTRAP_EMAIL", "CROSSREACH_BOOTSTRAP_PASSWORD",
	}
	for _, key := range keys {
		t.Setenv(key, "")
	}
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.HTTPAddr != ":8080" {
		t.Errorf("HTTPAddr = %q", cfg.HTTPAddr)
	}
	if cfg.DatabasePath != "./crossreach.db" {
		t.Errorf("DatabasePath = %q", cfg.DatabasePath)
	}
	if cfg.SessionTTL != 12*time.Hour {
		t.Errorf("SessionTTL = %v", cfg.SessionTTL)
	}
	if cfg.WorkerPoll != 500*time.Millisecond {
		t.Errorf("WorkerPoll = %v", cfg.WorkerPoll)
	}
	if cfg.WorkerLease != 30*time.Second {
		t.Errorf("WorkerLease = %v", cfg.WorkerLease)
	}
	if cfg.WorkerAttempts != 5 {
		t.Errorf("WorkerAttempts = %d", cfg.WorkerAttempts)
	}
	if cfg.BootstrapEmail != "coordinator@example.test" {
		t.Errorf("BootstrapEmail = %q", cfg.BootstrapEmail)
	}
}

func TestLoadAcceptsExplicitEnvironment(t *testing.T) {
	t.Setenv("CROSSREACH_HTTP_ADDR", "127.0.0.1:9090")
	t.Setenv("CROSSREACH_DATABASE_PATH", "/tmp/crossreach-explicit.db")
	t.Setenv("CROSSREACH_SESSION_TTL", "45m")
	t.Setenv("CROSSREACH_WORKER_POLL", "2s")
	t.Setenv("CROSSREACH_WORKER_LEASE", "90s")
	t.Setenv("CROSSREACH_WORKER_ATTEMPTS", "9")
	t.Setenv("CROSSREACH_BOOTSTRAP_EMAIL", "admin@example.test")
	t.Setenv("CROSSREACH_BOOTSTRAP_PASSWORD", "an-explicit-password")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.HTTPAddr != "127.0.0.1:9090" || cfg.DatabasePath != "/tmp/crossreach-explicit.db" {
		t.Fatalf("explicit addresses not loaded: %#v", cfg)
	}
	if cfg.SessionTTL != 45*time.Minute || cfg.WorkerPoll != 2*time.Second || cfg.WorkerLease != 90*time.Second {
		t.Fatalf("explicit durations not loaded: %#v", cfg)
	}
	if cfg.WorkerAttempts != 9 || cfg.BootstrapEmail != "admin@example.test" || cfg.BootstrapPassword != "an-explicit-password" {
		t.Fatalf("explicit scalar values not loaded: %#v", cfg)
	}
}

func TestLoadRejectsInvalidDurations(t *testing.T) {
	tests := []struct {
		name  string
		key   string
		value string
	}{
		{name: "session syntax", key: "CROSSREACH_SESSION_TTL", value: "tomorrow"},
		{name: "session zero", key: "CROSSREACH_SESSION_TTL", value: "0s"},
		{name: "poll negative", key: "CROSSREACH_WORKER_POLL", value: "-1s"},
		{name: "lease syntax", key: "CROSSREACH_WORKER_LEASE", value: "30"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("CROSSREACH_SESSION_TTL", "")
			t.Setenv("CROSSREACH_WORKER_POLL", "")
			t.Setenv("CROSSREACH_WORKER_LEASE", "")
			t.Setenv(test.key, test.value)
			_, err := Load()
			if err == nil || !strings.Contains(err.Error(), test.key) {
				t.Fatalf("Load() error = %v, want key %s", err, test.key)
			}
		})
	}
}

func TestLoadRejectsWorkerAttemptBounds(t *testing.T) {
	tests := []struct {
		value string
		want  string
	}{
		{value: "not-a-number", want: "integer"},
		{value: "0", want: "between 1 and 20"},
		{value: "21", want: "between 1 and 20"},
		{value: "-5", want: "between 1 and 20"},
	}
	for _, test := range tests {
		t.Run(test.value, func(t *testing.T) {
			t.Setenv("CROSSREACH_WORKER_ATTEMPTS", test.value)
			_, err := Load()
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("Load() error = %v, want %q", err, test.want)
			}
		})
	}
}

func TestLoadRejectsWhitespaceDatabasePath(t *testing.T) {
	t.Setenv("CROSSREACH_DATABASE_PATH", "   ")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("whitespace env should fall back, error = %v", err)
	}
	if cfg.DatabasePath != "./crossreach.db" {
		t.Fatalf("DatabasePath = %q, want fallback", cfg.DatabasePath)
	}
}

func TestHelpersReturnFallbacksAndErrors(t *testing.T) {
	t.Setenv("TEST_DURATION", "")
	gotDuration, err := duration("TEST_DURATION", 3*time.Second)
	if err != nil || gotDuration != 3*time.Second {
		t.Fatalf("duration fallback = %v, %v", gotDuration, err)
	}
	t.Setenv("TEST_DURATION", "250ms")
	gotDuration, err = duration("TEST_DURATION", time.Second)
	if err != nil || gotDuration != 250*time.Millisecond {
		t.Fatalf("duration explicit = %v, %v", gotDuration, err)
	}
	t.Setenv("TEST_INTEGER", "")
	gotInteger, err := integer("TEST_INTEGER", 7)
	if err != nil || gotInteger != 7 {
		t.Fatalf("integer fallback = %d, %v", gotInteger, err)
	}
	t.Setenv("TEST_INTEGER", "11")
	gotInteger, err = integer("TEST_INTEGER", 7)
	if err != nil || gotInteger != 11 {
		t.Fatalf("integer explicit = %d, %v", gotInteger, err)
	}
}
