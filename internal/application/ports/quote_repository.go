package ports

import (
	"context"

	"hopon-ride-service/internal/domain"
)

type QuoteRepository interface {
	Create(
		ctx context.Context,
		quote domain.Quote,
	) error

	GetByID(
		ctx context.Context,
		id string,
	) (domain.Quote, error)
}
