package usecase

import (
	"context"
	"errors"
	"github.com/google/uuid"
	"hopon-ride-service/internal/domain"
)

// Driver commands are idempotent in their target state, without replaying
// earlier transitions after the trip advances to a later state.
func (s *Service) driverTripTransition(ctx context.Context, rideID, driverID string, expected, next domain.RideStatus) (domain.Ride, error) {
	id, err := uuid.Parse(rideID)
	if err != nil || id == uuid.Nil {
		return domain.Ride{}, domain.ErrInvalidInput
	}
	driver, err := uuid.Parse(driverID)
	if err != nil || driver == uuid.Nil {
		return domain.Ride{}, domain.ErrInvalidInput
	}
	rideID, driverID = id.String(), driver.String()
	ride, err := s.Rides.GetByID(ctx, rideID)
	if err != nil {
		return domain.Ride{}, err
	}
	if !ride.AssignedToDriver(driverID) {
		return domain.Ride{}, domain.ErrForbidden
	}
	if ride.Status == next {
		return ride, nil
	}
	if ride.Status != expected {
		return domain.Ride{}, domain.ErrInvalidTransition
	}
	var finalFare *domain.Money
	if next == domain.RideCompleted {
		fare := ride.EstimatedFare
		finalFare = &fare
	}
	updated, err := s.Rides.Transition(ctx, rideID, expected, next, driverID, nil, finalFare)
	if !errors.Is(err, domain.ErrConflict) {
		return updated, err
	}
	current, lookupErr := s.Rides.GetByID(ctx, rideID)
	if lookupErr != nil {
		return domain.Ride{}, lookupErr
	}
	if current.AssignedToDriver(driverID) && current.Status == next {
		return current, nil
	}
	return domain.Ride{}, domain.ErrConflict
}
