package ports

import (
	"context"

	"hopon-ride-service/internal/domain"
)

type MatchRequest struct {
	RideID      string          `json:"ride_id"`
	Pickup      domain.GeoPoint `json:"pickup"`
	VehicleType string          `json:"vehicle_type"`
}

type MatchingClient interface {
	RequestMatch(ctx context.Context, request MatchRequest) error
}

// MatchCancellationClient is optional for existing matching adapters.
type MatchCancellationClient interface {
	CancelMatch(context.Context, string) error
}
