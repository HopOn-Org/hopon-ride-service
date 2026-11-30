package ports

import (
	"context"

	"hopon-ride-service/internal/domain"
)

type RouteProvider interface {
	ComputeRoute(
		ctx context.Context,
		pickup domain.GeoPoint,
		dropoff domain.GeoPoint,
	) (domain.RouteInfo, error)
}
