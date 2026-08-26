package identity

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/11DingKing/crossreach-deployment-core/internal/domain"
	"github.com/11DingKing/crossreach-deployment-core/internal/storage/sqlite"
)

func TestCanceledAuthenticationDoesNotContinueDatabaseWork(t *testing.T) {
	ctx := context.Background()
	store, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "identity.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	hash, err := HashPassword("strong-password-123")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 8, 27, 12, 0, 0, 0, time.UTC)
	if err := store.CreateOrganization(ctx, domain.Organization{ID: "owner", Name: "Owner", Kind: "robot_company", Region: "SEA", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := store.CreateUser(ctx, domain.User{ID: "user", OrganizationID: "owner", Email: "user@example.test", PasswordHash: hash, Role: domain.RoleCoordinator, Region: "SEA", Active: true, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	service := New(store, time.Hour, func() time.Time { return now })
	login, err := service.Login(ctx, "user@example.test", "strong-password-123")
	if err != nil {
		t.Fatal(err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	principal, err := service.Authenticate(canceled, login.Token)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Authenticate() error = %v, want context canceled", err)
	}
	if principal.UserID != "" {
		t.Fatalf("Authenticate() principal = %#v, want empty after cancellation", principal)
	}
}
