package usecase

import (
	"context"
	"hopon-ride-service/internal/application/ports"
	"strings"
	"time"

	"hopon-ride-service/internal/domain"
)

func (s *Service) CancelRide(
	ctx context.Context,
	rideID string,
	passengerID string,
	reason string,
) (domain.Ride, error) {
	return s.cancelRide(ctx, rideID, passengerID, reason, false)
}

// CancelSearch never cancels an already assigned ride, even if assignment races
// with the passenger's request. Transition compares the saved status atomically.
func (s *Service) CancelSearch(ctx context.Context, rideID, passengerID, reason string) (domain.Ride, error) {
	return s.cancelRide(ctx, rideID, passengerID, reason, true)
}

func (s *Service) cancelRide(ctx context.Context, rideID, passengerID, reason string, onlySearching bool) (domain.Ride, error) {
	ride, err := s.Rides.GetByID(ctx, rideID)
	if err != nil {
		return domain.Ride{}, err
	}

	if !ride.BelongsToPassenger(passengerID) {
		return domain.Ride{}, domain.ErrForbidden
	}
	if ride.Status == domain.RideCancelled {
		s.notifyMatchingCancellation(ctx, rideID)
		return ride, nil
	}
	if onlySearching && ride.Status != domain.RideSearching && ride.Status != domain.RideRequested {
		return domain.Ride{}, domain.ErrInvalidTransition
	}

	if !ride.CanBeCancelled() {
		return domain.Ride{},
			domain.ErrInvalidTransition
	}

	reason = strings.TrimSpace(reason)
	if len(reason) > 500 {
		return domain.Ride{}, domain.ErrInvalidInput
	}

	cancelled, err := s.Rides.Transition(
		ctx,
		rideID,
		ride.Status,
		domain.RideCancelled,
		passengerID,
		&reason,
		nil,
	)
	if err != nil {
		return domain.Ride{}, err
	}
	s.notifyMatchingCancellation(ctx, rideID)
	return cancelled, nil
}

func (s *Service) notifyMatchingCancellation(ctx context.Context, id string) {
	if notifier, ok := s.Matching.(ports.MatchCancellationClient); ok {
		c, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer cancel()
		_ = notifier.CancelMatch(c, id)
	}
}
