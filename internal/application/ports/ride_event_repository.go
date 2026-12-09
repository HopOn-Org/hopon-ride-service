package ports

import (
	"context"
	"hopon-ride-service/internal/domain"
	"time"
)

type RideEventRepository interface {
	ClaimPending(context.Context, int, time.Duration) ([]domain.RideStatusEvent, error)
	MarkDelivered(context.Context, string, string) error
	Retry(context.Context, string, string, time.Time, string) error
}
type RideEventPublisher interface {
	PublishRideEvent(context.Context, domain.RideStatusMessage) error
}
type RideEventSubscriber interface {
	SubscribeRideEvents(context.Context, string) (RideEventSubscription, error)
}
type RideEventSubscription interface {
	Events() <-chan domain.RideStatusMessage
	Close() error
}
