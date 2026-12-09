package usecase

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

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
	passengerUUID, passengerErr := uuid.Parse(passengerID)
	quoteUUID, quoteErr := uuid.Parse(quoteID)
	if passengerErr != nil || quoteErr != nil || passengerUUID == uuid.Nil || quoteUUID == uuid.Nil {
		return domain.Ride{}, domain.ErrInvalidInput
	}
	passengerID, quoteID = passengerUUID.String(), quoteUUID.String()
	if paymentMethod != domain.PaymentCash {
		return domain.Ride{}, domain.ErrInvalidInput
	}

	vehicleType = strings.ToUpper(
		strings.TrimSpace(vehicleType),
	)
	checkExisting := func(existing domain.Ride) (domain.Ride, error) {
		if existing.PassengerID != passengerID {
			return domain.Ride{}, domain.ErrNotFound
		}
		if existing.VehicleType != vehicleType || existing.PaymentMethod != paymentMethod {
			return domain.Ride{}, domain.ErrQuoteUsed
		}
		return existing, nil
	}
	if existing, err := s.Rides.GetByQuoteID(ctx, quoteID); err == nil {
		return checkExisting(existing)
	} else if !errors.Is(err, domain.ErrNotFound) {
		return domain.Ride{}, err
	}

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

	payload, err := json.Marshal(domain.DispatchPayload{
		RideID: ride.ID, VehicleType: ride.VehicleType,
		Pickup: ride.Pickup, Dropoff: ride.Dropoff,
	})
	if err != nil {
		return domain.Ride{}, err
	}
	event := domain.OutboxEvent{
		ID: uuid.NewString(), RideID: ride.ID,
		EventType: domain.RideDispatchRequested, Payload: payload,
		Status: domain.OutboxPending, NextAttemptAt: now, CreatedAt: now,
	}
	if err := s.Rides.CreateWithDispatch(ctx, ride, event); err != nil {
		if errors.Is(err, domain.ErrQuoteUsed) || errors.Is(err, domain.ErrActiveRideExists) {
			if existing, lookupErr := s.Rides.GetByQuoteID(ctx, quoteID); lookupErr == nil {
				return checkExisting(existing)
			} else if !errors.Is(lookupErr, domain.ErrNotFound) {
				return domain.Ride{}, lookupErr
			}
		}
		return domain.Ride{}, err
	}

	return ride, nil
}
