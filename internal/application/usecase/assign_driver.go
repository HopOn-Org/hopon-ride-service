package usecase

import (
	"context"
	"errors"
	"github.com/google/uuid"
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
	ids := []*string{&rideID, &driverID, &vehicleID}
	for _, id := range ids {
		parsed, err := uuid.Parse(*id)
		if err != nil || parsed == uuid.Nil {
			return domain.Ride{}, domain.ErrInvalidInput
		}
		*id = parsed.String()
	}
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

	if ride.Status == domain.RideNoDriverFound {
		return ride, nil
	}
	if !ride.Status.CanTransitionTo(domain.RideNoDriverFound) {
		return domain.Ride{}, domain.ErrInvalidTransition
	}

	result, err := s.Rides.Transition(ctx, rideID, ride.Status, domain.RideNoDriverFound, "matching-service", nil, nil)
	if errors.Is(err, domain.ErrConflict) {
		latest, e := s.Rides.GetByID(ctx, rideID)
		if e != nil {
			return domain.Ride{}, e
		}
		if latest.Status == domain.RideNoDriverFound {
			return latest, nil
		}
	}
	return result, err
}
