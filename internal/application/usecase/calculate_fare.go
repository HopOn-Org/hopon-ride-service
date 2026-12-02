package usecase

import (
	"context"
	"errors"
	"time"

	"hopon-ride-service/internal/application/ports"
	"hopon-ride-service/internal/domain"
)

type Service struct {
	Rides    ports.RideRepository
	Quotes   ports.QuoteRepository
	Pricing  ports.PricingRepository
	Routes   ports.RouteProvider
	Matching ports.MatchingClient
	Events   ports.EventPublisher
	QuoteTTL time.Duration
	Currency string
}

func NewService(
	rides ports.RideRepository,
	quotes ports.QuoteRepository,
	pricing ports.PricingRepository,
	routes ports.RouteProvider,
	matching ports.MatchingClient,
	events ports.EventPublisher,
	quoteTTL time.Duration,
	currency string,
) *Service {
	return &Service{
		Rides:    rides,
		Quotes:   quotes,
		Pricing:  pricing,
		Routes:   routes,
		Matching: matching,
		Events:   events,
		QuoteTTL: quoteTTL,
		Currency: currency,
	}
}

func calculateFare(
	distanceMeters int64,
	durationSeconds int64,
	rule domain.PricingRule,
) (domain.Money, error) {
	if distanceMeters <= 0 || durationSeconds <= 0 {
		return domain.Money{}, domain.ErrInvalidInput
	}

	if distanceMeters > 1_000_000 ||
		durationSeconds > 604_800 {
		return domain.Money{}, domain.ErrInvalidInput
	}

	if err := rule.Validate(); err != nil {
		return domain.Money{}, err
	}

	// Round each component to the nearest cent.
	distanceCharge := (distanceMeters*rule.PerKmRate.Cents + 500) / 1000
	timeCharge := (durationSeconds*rule.PerMinuteRate.Cents + 30) / 60
	total := rule.BaseFare.Cents + distanceCharge + timeCharge

	if total < rule.MinimumFare.Cents {
		total = rule.MinimumFare.Cents
	}

	return domain.Money{Cents: total}, nil
}

func (s *Service) CalculateFare(
	_ context.Context,
	distanceMeters int64,
	durationSeconds int64,
	rule domain.PricingRule,
) (domain.Money, error) {
	return calculateFare(
		distanceMeters,
		durationSeconds,
		rule,
	)
}

func isNotFound(err error) bool {
	return errors.Is(err, domain.ErrNotFound)
}
