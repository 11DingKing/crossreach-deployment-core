package identity_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/11DingKing/crossreach-deployment-core/internal/apperr"
	"github.com/11DingKing/crossreach-deployment-core/internal/domain"
	"github.com/11DingKing/crossreach-deployment-core/internal/identity"
	"github.com/11DingKing/crossreach-deployment-core/internal/storage/sqlite"
)

func identityStore(t *testing.T) *sqlite.Store {
	t.Helper()
	store, err := sqlite.Open(context.Background(), filepath.Join(t.TempDir(), "identity.db"))
	if err != nil {
		t.Fatalf("sqlite.Open() error = %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func TestBootstrapCreatesDistinctRolesAndIsRepeatable(t *testing.T) {
	store := identityStore(t)
	now := time.Date(2026, 8, 26, 12, 0, 0, 0, time.UTC)
	if err := identity.Bootstrap(context.Background(), store, "owner@example.test", "a-secure-bootstrap-password", now); err != nil {
		t.Fatalf("Bootstrap() error = %v", err)
	}
	if err := identity.Bootstrap(context.Background(), store, "owner@example.test", "a-secure-bootstrap-password", now); err != nil {
		t.Fatalf("second Bootstrap() error = %v", err)
	}
	emails := []string{
		"owner@example.test", "partner@example.test", "beneficiary@example.test",
		"engineer@example.test", "trainer@example.test", "inspector@example.test",
	}
	wantRoles := []domain.Role{
		domain.RoleCoordinator, domain.RolePartner, domain.RoleBeneficiary,
		domain.RoleEngineer, domain.RoleTrainer, domain.RoleInspector,
	}
	for index, email := range emails {
		user, err := store.FindUserByEmail(context.Background(), email)
		if err != nil {
			t.Fatalf("FindUserByEmail(%q) error = %v", email, err)
		}
		if user.Role != wantRoles[index] || !user.Active || user.Region != "SEA" {
			t.Errorf("bootstrap user %q = %#v", email, user)
		}
		if err := bcrypt.CompareHashAndPassword(user.PasswordHash, []byte("a-secure-bootstrap-password")); err != nil {
			t.Errorf("bootstrap password for %q does not match: %v", email, err)
		}
	}
	var users int
	if err := store.DB().QueryRow(`SELECT COUNT(*) FROM users`).Scan(&users); err != nil {
		t.Fatalf("count users error = %v", err)
	}
	if users != 6 {
		t.Fatalf("user count = %d, want 6", users)
	}
}

func TestLoginAuthenticateAndLogoutRevokesPersistedSession(t *testing.T) {
	store := identityStore(t)
	now := time.Date(2026, 8, 26, 12, 0, 0, 0, time.UTC)
	if err := identity.Bootstrap(context.Background(), store, "owner@example.test", "a-secure-bootstrap-password", now); err != nil {
		t.Fatalf("Bootstrap() error = %v", err)
	}
	clock := now
	service := identity.New(store, 45*time.Minute, func() time.Time { return clock })
	result, err := service.Login(context.Background(), "  OWNER@EXAMPLE.TEST ", "a-secure-bootstrap-password")
	if err != nil {
		t.Fatalf("Login() error = %v", err)
	}
	if result.Token == "" || len(result.Token) < 40 {
		t.Fatalf("Login() token = %q", result.Token)
	}
	if !result.ExpiresAt.Equal(now.Add(45 * time.Minute)) {
		t.Fatalf("Login() expiry = %v", result.ExpiresAt)
	}
	if result.Principal.Role != domain.RoleCoordinator || result.Principal.OrganizationID != "org_robot" {
		t.Fatalf("Login() principal = %#v", result.Principal)
	}
	hash := sha256.Sum256([]byte(result.Token))
	var stored []byte
	if err := store.DB().QueryRow(`SELECT token_hash FROM sessions WHERE id=?`, result.Principal.SessionID).Scan(&stored); err != nil {
		t.Fatalf("read stored token hash: %v", err)
	}
	if string(stored) != string(hash[:]) || string(stored) == result.Token {
		t.Fatal("database does not contain the expected one-way token hash")
	}

	clock = now.Add(5 * time.Minute)
	principal, err := service.Authenticate(context.Background(), result.Token)
	if err != nil {
		t.Fatalf("Authenticate() error = %v", err)
	}
	if principal != result.Principal {
		t.Fatalf("Authenticate() principal = %#v, want %#v", principal, result.Principal)
	}
	var lastSeen int64
	if err := store.DB().QueryRow(`SELECT last_seen_at FROM sessions WHERE id=?`, principal.SessionID).Scan(&lastSeen); err != nil {
		t.Fatalf("read last_seen_at: %v", err)
	}
	if lastSeen != clock.UnixMilli() {
		t.Fatalf("last_seen_at = %d, want %d", lastSeen, clock.UnixMilli())
	}

	clock = now.Add(10 * time.Minute)
	if err := service.Logout(context.Background(), principal); err != nil {
		t.Fatalf("Logout() error = %v", err)
	}
	_, err = service.Authenticate(context.Background(), result.Token)
	if !apperr.IsCode(err, apperr.CodeUnauthenticated) {
		t.Fatalf("Authenticate(after logout) error = %v, want unauthenticated", err)
	}
	if err := service.Logout(context.Background(), principal); !apperr.IsCode(err, apperr.CodeUnauthenticated) {
		t.Fatalf("second Logout() error = %v, want unauthenticated", err)
	}
}

func TestLoginRejectsInvalidCredentialsWithoutCreatingSession(t *testing.T) {
	store := identityStore(t)
	now := time.Date(2026, 8, 26, 12, 0, 0, 0, time.UTC)
	if err := identity.Bootstrap(context.Background(), store, "owner@example.test", "a-secure-bootstrap-password", now); err != nil {
		t.Fatalf("Bootstrap() error = %v", err)
	}
	service := identity.New(store, time.Hour, func() time.Time { return now })
	tests := []struct {
		name     string
		email    string
		password string
		code     apperr.Code
	}{
		{name: "empty email", email: "", password: "password", code: apperr.CodeInvalid},
		{name: "empty password", email: "owner@example.test", password: "", code: apperr.CodeInvalid},
		{name: "unknown user", email: "missing@example.test", password: "a-secure-bootstrap-password", code: apperr.CodeUnauthenticated},
		{name: "wrong password", email: "owner@example.test", password: "wrong-password", code: apperr.CodeUnauthenticated},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := service.Login(context.Background(), test.email, test.password)
			if !apperr.IsCode(err, test.code) {
				t.Fatalf("Login() error = %v, want %s", err, test.code)
			}
		})
	}
	var count int
	if err := store.DB().QueryRow(`SELECT COUNT(*) FROM sessions`).Scan(&count); err != nil {
		t.Fatalf("count sessions error = %v", err)
	}
	if count != 0 {
		t.Fatalf("invalid login created %d sessions", count)
	}
}

func TestExpiredSessionFailsAuthentication(t *testing.T) {
	store := identityStore(t)
	now := time.Date(2026, 8, 26, 12, 0, 0, 0, time.UTC)
	if err := identity.Bootstrap(context.Background(), store, "owner@example.test", "a-secure-bootstrap-password", now); err != nil {
		t.Fatalf("Bootstrap() error = %v", err)
	}
	clock := now
	service := identity.New(store, time.Minute, func() time.Time { return clock })
	result, err := service.Login(context.Background(), "owner@example.test", "a-secure-bootstrap-password")
	if err != nil {
		t.Fatalf("Login() error = %v", err)
	}
	clock = now.Add(time.Minute)
	_, err = service.Authenticate(context.Background(), result.Token)
	if !apperr.IsCode(err, apperr.CodeUnauthenticated) {
		t.Fatalf("Authenticate(expired) error = %v, want unauthenticated", err)
	}
}

func TestAuthenticationHonorsCanceledContext(t *testing.T) {
	store := identityStore(t)
	now := time.Now().UTC()
	if err := identity.Bootstrap(context.Background(), store, "owner@example.test", "a-secure-bootstrap-password", now); err != nil {
		t.Fatalf("Bootstrap() error = %v", err)
	}
	service := identity.New(store, time.Hour, func() time.Time { return now })
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := service.Login(ctx, "owner@example.test", "a-secure-bootstrap-password")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Login(canceled) error = %v, want context canceled", err)
	}
}

func TestHashPasswordEnforcesMinimumLengthAndProducesSaltedHashes(t *testing.T) {
	if _, err := identity.HashPassword("too-short"); !apperr.IsCode(err, apperr.CodeInvalid) {
		t.Fatalf("HashPassword(short) error = %v", err)
	}
	first, err := identity.HashPassword("a-long-enough-password")
	if err != nil {
		t.Fatalf("HashPassword(first) error = %v", err)
	}
	second, err := identity.HashPassword("a-long-enough-password")
	if err != nil {
		t.Fatalf("HashPassword(second) error = %v", err)
	}
	if string(first) == string(second) {
		t.Fatal("bcrypt hashes are identical; expected independent salts")
	}
	if bcrypt.CompareHashAndPassword(first, []byte("a-long-enough-password")) != nil {
		t.Fatal("first hash does not verify")
	}
	if bcrypt.CompareHashAndPassword(second, []byte("a-long-enough-password")) != nil {
		t.Fatal("second hash does not verify")
	}
}
