package usecase

import (
	"context"

	"hopon-ride-service/internal/domain"
)

func (s *Service) ListPassengerRides(
	ctx context.Context,
	passengerID string,
) ([]domain.Ride, error) {
	return s.Rides.ListByPassenger(
		ctx,
		passengerID,
		50,
	)
}

func (s *Service) ListDriverRides(
	ctx context.Context,
	driverID string,
) ([]domain.Ride, error) {
	return s.Rides.ListByDriver(
		ctx,
		driverID,
		50,
	)
}

func (s *Service) GetActiveDriverRide(
	ctx context.Context,
	driverID string,
) (domain.Ride, error) {
	return s.Rides.GetActiveByDriver(
		ctx,
		driverID,
	)
}
