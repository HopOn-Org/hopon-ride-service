package usecase

import (
	"context"
	"hopon-ride-service/internal/domain"
)

func (s *Service) StartRide(ctx context.Context, rideID, driverID string) (domain.Ride, error) {
	return s.driverTripTransition(ctx, rideID, driverID, domain.RideDriverArrived, domain.RideInProgress)
}
