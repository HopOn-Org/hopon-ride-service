package ports

import (
	"context"
	"hopon-ride-service/internal/domain"
	"time"
)

type OutboxRepository interface {
	ClaimPending(context.Context, int, time.Duration) ([]domain.OutboxEvent, error)
	MarkDelivered(context.Context, string, string) error
	Retry(context.Context, string, string, time.Time, string) error
	MarkDead(context.Context, string, string, string) error
	ListExpiredSearchingRides(context.Context, time.Time, int) ([]string, error)
	RequeueDead(context.Context, string) error
}

type DispatchMatchingClient interface {
	MatchingClient
	MatchCancellationClient
}
