package usecase

import (
	"context"
	"hopon-ride-service/internal/domain"
)

func (s *Service) DriverArrived(ctx context.Context, rideID, driverID string) (domain.Ride, error) {
	return s.driverTripTransition(ctx, rideID, driverID, domain.RideDriverAssigned, domain.RideDriverArrived)
}
