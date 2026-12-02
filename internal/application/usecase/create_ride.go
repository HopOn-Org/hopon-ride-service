package usecase

import (
	"context"
	"strings"
	"time"

	"hopon-ride-service/internal/application/ports"
	"hopon-ride-service/internal/domain"

	"github.com/google/uuid"
)

func (s *Service) CreateRide(
	ctx context.Context,
	passengerID string,
	quoteID string,
	vehicleType string,
	paymentMethod domain.PaymentMethod,
) (domain.Ride, error) {
	if paymentMethod != domain.PaymentCash {
		return domain.Ride{}, domain.ErrInvalidInput
	}

	vehicleType = strings.ToUpper(
		strings.TrimSpace(vehicleType),
	)

	quote, err := s.GetQuote(
		ctx,
		quoteID,
		passengerID,
	)
	if err != nil {
		return domain.Ride{}, err
	}

	fare, ok := quote.FareFor(vehicleType)
	if !ok {
		return domain.Ride{}, domain.ErrPricingNotFound
	}

	now := time.Now().UTC()

	ride := domain.Ride{
		ID:                 uuid.NewString(),
		PassengerID:        passengerID,
		QuoteID:            quote.ID,
		VehicleType:        vehicleType,
		Pickup:             quote.Pickup,
		Dropoff:            quote.Dropoff,
		EstimatedDistanceM: quote.Route.DistanceMeters,
		EstimatedDurationS: quote.Route.DurationSeconds,
		EstimatedFare:      fare.EstimatedFare,
		Currency:           quote.Currency,
		PaymentMethod:      paymentMethod,
		Status:             domain.RideSearching,
		RequestedAt:        now,
		Version:            1,
	}

	if err := s.Rides.Create(ctx, ride); err != nil {
		return domain.Ride{}, err
	}

	if s.Matching != nil {
		_ = s.Matching.RequestMatch(
			ctx,
			ports.MatchRequest{
				RideID:      ride.ID,
				Pickup:      ride.Pickup,
				VehicleType: vehicleType,
			},
		)
	}

	return ride, nil
}
