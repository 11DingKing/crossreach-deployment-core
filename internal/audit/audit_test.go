package audit

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/11DingKing/crossreach-deployment-core/internal/domain"
)

func TestRequestIDRoundTripDoesNotUseStringContextKeys(t *testing.T) {
	ctx := WithRequestID(context.Background(), "request-123")
	if got := RequestID(ctx); got != "request-123" {
		t.Fatalf("RequestID() = %q", got)
	}
	if got := RequestID(context.Background()); got != "" {
		t.Fatalf("RequestID(empty) = %q", got)
	}
}

func TestEventBindsActorRequestObjectAndStructuredDetail(t *testing.T) {
	now := time.Date(2026, 8, 26, 8, 45, 0, 0, time.FixedZone("ICT", 7*60*60))
	principal := domain.Principal{UserID: "user-1", OrganizationID: "org-1",
		Role: domain.RoleCoordinator, Region: "SEA"}
	ctx := WithRequestID(context.Background(), "request-456")
	event, err := Event(ctx, principal, "batch.arrival", "device_batch", "batch-1", "success",
		map[string]any{"quantity": 8, "customs_reference": "CUS-9"}, now)
	if err != nil {
		t.Fatalf("Event() error = %v", err)
	}
	if !strings.HasPrefix(event.ID, "aud_") {
		t.Fatalf("Event ID = %q", event.ID)
	}
	if event.OrganizationID != principal.OrganizationID || event.ActorUserID != principal.UserID {
		t.Fatalf("event actor = %#v", event)
	}
	if event.RequestID != "request-456" || event.Action != "batch.arrival" {
		t.Fatalf("event request/action = %#v", event)
	}
	if event.ObjectType != "device_batch" || event.ObjectID != "batch-1" || event.Outcome != "success" {
		t.Fatalf("event object = %#v", event)
	}
	if event.CreatedAt.Location() != time.UTC || !event.CreatedAt.Equal(now) {
		t.Fatalf("event CreatedAt = %v", event.CreatedAt)
	}
	var detail map[string]any
	if err := json.Unmarshal(event.Detail, &detail); err != nil {
		t.Fatalf("detail JSON error = %v", err)
	}
	if detail["quantity"] != float64(8) || detail["customs_reference"] != "CUS-9" {
		t.Fatalf("event detail = %#v", detail)
	}
}

func TestEventRejectsUnserializableDetail(t *testing.T) {
	principal := domain.Principal{UserID: "user", OrganizationID: "org"}
	_, err := Event(context.Background(), principal, "invalid", "object", "id", "failed",
		map[string]any{"channel": make(chan int)}, time.Now())
	if err == nil {
		t.Fatal("Event() error = nil for channel detail")
	}
}
