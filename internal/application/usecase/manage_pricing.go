package usecase

import (
	"context"
	"strings"
	"time"

	"hopon-ride-service/internal/domain"

	"github.com/google/uuid"
)

func (s *Service) ListPricingRules(
	ctx context.Context,
) ([]domain.PricingRule, error) {
	return s.Pricing.ListAll(ctx)
}

func (s *Service) CreatePricingRule(
	ctx context.Context,
	rule domain.PricingRule,
) (domain.PricingRule, error) {
	rule.ID = uuid.NewString()
	rule.VehicleType = strings.ToUpper(
		strings.TrimSpace(rule.VehicleType),
	)
	rule.Currency = s.Currency
	rule.Active = false
	rule.CreatedAt = time.Now().UTC()

	if err := rule.Validate(); err != nil {
		return domain.PricingRule{}, err
	}

	if err := s.Pricing.Create(ctx, rule); err != nil {
		return domain.PricingRule{}, err
	}

	return rule, nil
}

func (s *Service) ActivatePricingRule(
	ctx context.Context,
	ruleID string,
) error {
	return s.Pricing.Activate(ctx, ruleID)
}
