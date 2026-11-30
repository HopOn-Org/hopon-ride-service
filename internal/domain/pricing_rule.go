package domain

import (
	"strings"
	"time"
)

type PricingRule struct {
	ID            string
	VehicleType   string
	BaseFare      Money
	PerKmRate     Money
	PerMinuteRate Money
	MinimumFare   Money
	Currency      string
	Version       int
	Active        bool
	CreatedAt     time.Time
}

func (r PricingRule) Validate() error {
	if strings.TrimSpace(r.VehicleType) == "" {
		return ErrInvalidInput
	}

	if len(r.Currency) != 3 {
		return ErrInvalidInput
	}

	if r.BaseFare.Validate() != nil ||
		r.PerKmRate.Validate() != nil ||
		r.PerMinuteRate.Validate() != nil ||
		r.MinimumFare.Validate() != nil {
		return ErrInvalidInput
	}

	return nil
}
