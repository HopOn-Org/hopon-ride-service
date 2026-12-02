package usecase

import (
	"context"
	"strings"

	"hopon-ride-service/internal/domain"
)

func (s *Service) CancelRide(
	ctx context.Context,
	rideID string,
	passengerID string,
	reason string,
) (domain.Ride, error) {
	ride, err := s.Rides.GetByID(ctx, rideID)
	if err != nil {
		return domain.Ride{}, err
	}

	if !ride.BelongsToPassenger(passengerID) {
		return domain.Ride{}, domain.ErrForbidden
	}

	if !ride.CanBeCancelled() {
		return domain.Ride{},
			domain.ErrInvalidTransition
	}

	reason = strings.TrimSpace(reason)
	if len(reason) > 500 {
		return domain.Ride{}, domain.ErrInvalidInput
	}

	return s.Rides.Transition(
		ctx,
		rideID,
		ride.Status,
		domain.RideCancelled,
		passengerID,
		&reason,
		nil,
	)
}
