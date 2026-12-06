package dto

import "hopon-ride-service/internal/domain"

type CreateRideRequest struct {
	QuoteID       string               `json:"quote_id"`
	VehicleType   string               `json:"vehicle_type"`
	PaymentMethod domain.PaymentMethod `json:"payment_method"`
}

type CancelRideRequest struct {
	Reason        string `json:"reason"`
	OnlySearching bool   `json:"only_searching"`
}

type AssignDriverRequest struct {
	DriverID  string `json:"driver_id"`
	VehicleID string `json:"vehicle_id"`
}

type CreatePricingRuleRequest struct {
	VehicleType      string `json:"vehicle_type"`
	BaseFareCents    int64  `json:"base_fare_cents"`
	PerKmCents       int64  `json:"per_km_cents"`
	PerMinuteCents   int64  `json:"per_minute_cents"`
	MinimumFareCents int64  `json:"minimum_fare_cents"`
}
