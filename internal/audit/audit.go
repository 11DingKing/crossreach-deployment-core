package audit

import (
	"context"
	"encoding/json"
	"time"

	"github.com/11DingKing/crossreach-deployment-core/internal/domain"
)

type requestIDKey struct{}

func WithRequestID(ctx context.Context, requestID string) context.Context {
	return context.WithValue(ctx, requestIDKey{}, requestID)
}

func RequestID(ctx context.Context) string {
	value, _ := ctx.Value(requestIDKey{}).(string)
	return value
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
	return domain.AuditEvent{
		ID:             id,
		OrganizationID: principal.OrganizationID,
		ActorUserID:    principal.UserID,
		RequestID:      RequestID(ctx),
		Action:         action,
		ObjectType:     objectType,
		ObjectID:       objectID,
		Outcome:        outcome,
		Detail:         payload,
		CreatedAt:      now.UTC(),
	}, nil
}
