package usecase

import (
	"context"
	"errors"
	"hopon-ride-service/internal/domain"
)

func samePersistedAssignment(ride domain.Ride, driverID, vehicleID string) bool {
	if driverID == "" || vehicleID == "" || ride.DriverID == nil || ride.VehicleID == nil || *ride.DriverID != driverID || *ride.VehicleID != vehicleID {
		return false
	}
	switch ride.Status {
	case domain.RideDriverAssigned, domain.RideDriverArrived, domain.RideInProgress, domain.RideCompleted:
		return true
	default:
		return false
	}
}

func (s *Service) AssignDriver(ctx context.Context, rideID, driverID, vehicleID string) (domain.Ride, error) {
	ride, err := s.Rides.GetByID(ctx, rideID)
	if err != nil {
		return domain.Ride{}, err
	}
	if samePersistedAssignment(ride, driverID, vehicleID) {
		return ride, nil
	}
	if driverID == "" || vehicleID == "" || ride.DriverID != nil || ride.VehicleID != nil || !ride.Status.CanTransitionTo(domain.RideDriverAssigned) {
		return domain.Ride{}, domain.ErrInvalidTransition
	}
	assigned, err := s.Rides.AssignDriver(ctx, rideID, driverID, vehicleID)
	if errors.Is(err, domain.ErrConflict) {
		// Concurrent callbacks may both read SEARCHING. The SQL conditional update
		// permits one winner; the loser can acknowledge only that same assignment.
		latest, readErr := s.Rides.GetByID(ctx, rideID)
		if readErr != nil {
			return domain.Ride{}, readErr
		}
		if samePersistedAssignment(latest, driverID, vehicleID) {
			return latest, nil
		}
	}
	if err == nil && !samePersistedAssignment(assigned, driverID, vehicleID) {
		return domain.Ride{}, domain.ErrInvalidTransition
	}
	return assigned, err
}

func (s *Service) MarkNoDriver(ctx context.Context, rideID string) (domain.Ride, error) {
	ride, err := s.Rides.GetByID(ctx, rideID)
	if err != nil {
		return domain.Ride{}, err
	}
	if !ride.Status.CanTransitionTo(domain.RideNoDriverFound) {
		return domain.Ride{}, domain.ErrInvalidTransition
	}
	return s.Rides.Transition(ctx, rideID, ride.Status, domain.RideNoDriverFound, "matching-service", nil, nil)
}
