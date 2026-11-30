package ports

import (
	"context"

	"hopon-ride-service/internal/domain"
)

type PricingRepository interface {
	ListActive(
		ctx context.Context,
	) ([]domain.PricingRule, error)

	ListAll(
		ctx context.Context,
	) ([]domain.PricingRule, error)

	Create(
		ctx context.Context,
		rule domain.PricingRule,
	) error

	Activate(
		ctx context.Context,
		ruleID string,
	) error
}
