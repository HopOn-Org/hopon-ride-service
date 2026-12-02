package usecase

import (
	"context"
	"time"

	"hopon-ride-service/internal/domain"
)

func (s *Service) GetQuote(
	ctx context.Context,
	quoteID string,
	passengerID string,
) (domain.Quote, error) {
	quote, err := s.Quotes.GetByID(ctx, quoteID)
	if err != nil {
		return domain.Quote{}, err
	}

	if quote.PassengerID != passengerID {
		return domain.Quote{}, domain.ErrNotFound
	}

	if quote.IsExpired(time.Now().UTC()) {
		return domain.Quote{}, domain.ErrQuoteExpired
	}

	return quote, nil
}
