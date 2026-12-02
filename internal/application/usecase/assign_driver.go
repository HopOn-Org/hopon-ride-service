package usecase

import (
	"context"

	"hopon-ride-service/internal/domain"
)

func (s *Service) AssignDriver(
	ctx context.Context,
	rideID string,
	driverID string,
	vehicleID string,
) (domain.Ride, error) {
	ride, err := s.Rides.GetByID(ctx, rideID)
	if err != nil {
		return domain.Ride{}, err
	}

	if !ride.Status.CanTransitionTo(
		domain.RideDriverAssigned,
	) {
		return domain.Ride{},
			domain.ErrInvalidTransition
	}

	return s.Rides.AssignDriver(
		ctx,
		rideID,
		driverID,
		vehicleID,
	)
}

func (s *Service) MarkNoDriver(
	ctx context.Context,
	rideID string,
) (domain.Ride, error) {
	ride, err := s.Rides.GetByID(ctx, rideID)
	if err != nil {
		return domain.Ride{}, err
	}

	if !ride.Status.CanTransitionTo(
		domain.RideNoDriverFound,
	) {
		return domain.Ride{},
			domain.ErrInvalidTransition
	}

	return s.Rides.Transition(
		ctx,
		rideID,
		ride.Status,
		domain.RideNoDriverFound,
		"matching-service",
		nil,
		nil,
	)
}
