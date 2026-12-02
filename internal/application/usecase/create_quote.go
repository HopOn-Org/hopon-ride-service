package usecase

import (
	"context"
	"fmt"
	"time"

	"hopon-ride-service/internal/domain"

	"github.com/google/uuid"
)

func (s *Service) CreateQuote(
	ctx context.Context,
	passengerID string,
	pickup domain.GeoPoint,
	dropoff domain.GeoPoint,
) (domain.Quote, error) {
	if _, err := uuid.Parse(passengerID); err != nil {
		return domain.Quote{}, domain.ErrInvalidInput
	}

	if err := pickup.Validate(); err != nil {
		return domain.Quote{}, domain.ErrInvalidInput
	}

	if err := dropoff.Validate(); err != nil {
		return domain.Quote{}, domain.ErrInvalidInput
	}

	if pickup.Equal(dropoff) {
		return domain.Quote{}, domain.ErrInvalidInput
	}

	route, err := s.Routes.ComputeRoute(
		ctx,
		pickup,
		dropoff,
	)
	if err != nil {
		return domain.Quote{}, err
	}

	rules, err := s.Pricing.ListActive(ctx)
	if err != nil {
		return domain.Quote{}, err
	}

	if len(rules) == 0 {
		return domain.Quote{},
			fmt.Errorf("no active pricing rules: %w",
				domain.ErrPricingNotFound)
	}

	fares := make([]domain.QuoteFare, 0, len(rules))

	for _, rule := range rules {
		if rule.Currency != s.Currency {
			continue
		}

		fare, err := calculateFare(
			route.DistanceMeters,
			route.DurationSeconds,
			rule,
		)
		if err != nil {
			return domain.Quote{}, err
		}

		fares = append(fares, domain.QuoteFare{
			VehicleType:    rule.VehicleType,
			PricingRuleID:  rule.ID,
			PricingVersion: rule.Version,
			EstimatedFare:  fare,
		})
	}

	if len(fares) == 0 {
		return domain.Quote{}, domain.ErrPricingNotFound
	}

	now := time.Now().UTC()

	quote := domain.Quote{
		ID:          uuid.NewString(),
		PassengerID: passengerID,
		Pickup:      pickup,
		Dropoff:     dropoff,
		Route:       route,
		Currency:    s.Currency,
		Fares:       fares,
		CreatedAt:   now,
		ExpiresAt:   now.Add(s.QuoteTTL),
	}

	if err := s.Quotes.Create(ctx, quote); err != nil {
		return domain.Quote{}, err
	}

	return quote, nil
}
