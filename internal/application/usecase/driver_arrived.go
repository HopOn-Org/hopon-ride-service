package usecase

import (
	"context"

	"hopon-ride-service/internal/domain"
)

func (s *Service) DriverArrived(
	ctx context.Context,
	rideID string,
	driverID string,
) (domain.Ride, error) {
	ride, err := s.Rides.GetByID(ctx, rideID)
	if err != nil {
		return domain.Ride{}, err
	}

	if !ride.AssignedToDriver(driverID) {
		return domain.Ride{}, domain.ErrForbidden
	}

	if !ride.Status.CanTransitionTo(
		domain.RideDriverArrived,
	) {
		return domain.Ride{},
			domain.ErrInvalidTransition
	}

	return s.Rides.Transition(
		ctx,
		rideID,
		ride.Status,
		domain.RideDriverArrived,
		driverID,
		nil,
		nil,
	)
}
