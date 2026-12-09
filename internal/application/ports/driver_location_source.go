package ports

import (
	"context"
	"hopon-ride-service/internal/domain"
)

type DriverLocationSubscription interface {
	Messages() <-chan domain.DriverGPS
	Close() error
}
type DriverLocationSource interface {
	GetLatest(context.Context, string) (domain.DriverGPS, error)
	Subscribe(context.Context, string) (DriverLocationSubscription, error)
}
type TrackingETAProvider interface {
	CalculateETA(context.Context, domain.GeoPoint, domain.GeoPoint) (domain.TrackingETA, error)
}
