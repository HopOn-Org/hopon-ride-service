package usecase

import (
	"context"

	"hopon-ride-service/internal/domain"
)

func (s *Service) GetRide(
	ctx context.Context,
	rideID string,
	userID string,
	admin bool,
) (domain.Ride, error) {
	ride, err := s.Rides.GetByID(ctx, rideID)
	if err != nil {
		return domain.Ride{}, err
	}

	if admin ||
		ride.BelongsToPassenger(userID) ||
		ride.AssignedToDriver(userID) {
		return ride, nil
	}

	return domain.Ride{}, domain.ErrNotFound
}
