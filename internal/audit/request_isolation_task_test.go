package audit

import (
	"context"
	"testing"
	"time"

	"github.com/11DingKing/crossreach-deployment-core/internal/domain"
)

func TestBackgroundAuditDoesNotInheritPreviousRequestID(t *testing.T) {
	principal := domain.Principal{UserID: "coordinator", OrganizationID: "owner", Role: domain.RoleCoordinator, Region: "SEA"}
	now := time.Date(2026, 8, 27, 16, 0, 0, 0, time.UTC)
	first, err := Event(WithRequestID(context.Background(), "http-request-77"), principal, "arrival.confirm", "device_batch", "batch", "success", map[string]string{"source": "http"}, now)
	if err != nil {
		t.Fatal(err)
	}
	if first.RequestID != "http-request-77" {
		t.Fatalf("first audit request ID = %q, want http-request-77", first.RequestID)
	}
	background, err := Event(context.Background(), principal, "arrival.reconcile", "device_batch", "batch", "success", map[string]string{"source": "worker"}, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if background.RequestID != "" {
		t.Fatalf("background audit request ID = %q, want empty", background.RequestID)
	}
	if background.Action != "arrival.reconcile" {
		t.Fatalf("background audit action = %q, want arrival.reconcile", background.Action)
	}
}
