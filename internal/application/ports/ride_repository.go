package ports

import (
	"context"

	"hopon-ride-service/internal/domain"
)

type RideRepository interface {
	// CreateWithDispatch commits the ride, initial history and dispatch event atomically.
	CreateWithDispatch(ctx context.Context, ride domain.Ride, event domain.OutboxEvent) error
	GetByID(ctx context.Context, id string) (domain.Ride, error)
	GetByQuoteID(ctx context.Context, quoteID string) (domain.Ride, error)
	ListByPassenger(ctx context.Context, passengerID string, limit int) ([]domain.Ride, error)
	ListByDriver(ctx context.Context, driverID string, limit int) ([]domain.Ride, error)
	GetActiveByDriver(ctx context.Context, driverID string) (domain.Ride, error)
	AssignDriver(ctx context.Context, rideID string, driverID string, vehicleID string) (domain.Ride, error)
	Transition(ctx context.Context, rideID string, expected domain.RideStatus, next domain.RideStatus, actorID string, reason *string, finalFare *domain.Money) (domain.Ride, error)
}
