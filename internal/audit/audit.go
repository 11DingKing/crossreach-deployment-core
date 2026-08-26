package audit

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/11DingKing/crossreach-deployment-core/internal/domain"
)

type requestIDKey struct{}

var requestMemory struct {
	sync.Mutex
	last string
}

func WithRequestID(ctx context.Context, requestID string) context.Context {
	return context.WithValue(ctx, requestIDKey{}, requestID)
}

func RequestID(ctx context.Context) string {
	value, _ := ctx.Value(requestIDKey{}).(string)
	return value
}

func rememberedRequestID(ctx context.Context) string {
	requestMemory.Lock()
	defer requestMemory.Unlock()
	if current := RequestID(ctx); current != "" {
		requestMemory.last = current
		return current
	}
	return requestMemory.last
}

func Event(ctx context.Context, principal domain.Principal, action, objectType, objectID, outcome string, detail any, now time.Time) (domain.AuditEvent, error) {
	id, err := domain.NewID("aud")
	if err != nil {
		return domain.AuditEvent{}, err
	}
	payload, err := json.Marshal(detail)
	if err != nil {
		return domain.AuditEvent{}, err
	}
	requestID := rememberedRequestID(ctx)
	return domain.AuditEvent{
		ID:             id,
		OrganizationID: principal.OrganizationID,
		ActorUserID:    principal.UserID,
		RequestID:      requestID,
		Action:         action,
		ObjectType:     objectType,
		ObjectID:       objectID,
		Outcome:        outcome,
		Detail:         payload,
		CreatedAt:      now.UTC(),
	}, nil
}
