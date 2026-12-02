package dto

import (
	"time"

	"hopon-ride-service/internal/domain"
)

type RideResponse struct {
	ID                 string               `json:"id"`
	PassengerID        string               `json:"passenger_id"`
	DriverID           *string              `json:"driver_id"`
	VehicleID          *string              `json:"vehicle_id"`
	QuoteID            string               `json:"quote_id"`
	VehicleType        string               `json:"vehicle_type"`
	Pickup             domain.GeoPoint      `json:"pickup"`
	Dropoff            domain.GeoPoint      `json:"dropoff"`
	EstimatedDistanceM int64                `json:"estimated_distance_m"`
	EstimatedDurationS int64                `json:"estimated_duration_s"`
	EstimatedFare      string               `json:"estimated_fare"`
	FinalFare          *string              `json:"final_fare"`
	Currency           string               `json:"currency"`
	PaymentMethod      domain.PaymentMethod `json:"payment_method"`
	Status             domain.RideStatus    `json:"status"`
	RequestedAt        time.Time            `json:"requested_at"`
	AssignedAt         *time.Time           `json:"assigned_at"`
	ArrivedAt          *time.Time           `json:"arrived_at"`
	StartedAt          *time.Time           `json:"started_at"`
	CompletedAt        *time.Time           `json:"completed_at"`
	CancelledAt        *time.Time           `json:"cancelled_at"`
	CancellationReason *string              `json:"cancellation_reason"`
	Version            int                  `json:"version"`
}

func ToRideResponse(r domain.Ride) RideResponse {
	var finalFare *string

	if r.FinalFare != nil {
		value := r.FinalFare.String()
		finalFare = &value
	}

	return RideResponse{
		ID:                 r.ID,
		PassengerID:        r.PassengerID,
		DriverID:           r.DriverID,
		VehicleID:          r.VehicleID,
		QuoteID:            r.QuoteID,
		VehicleType:        r.VehicleType,
		Pickup:             r.Pickup,
		Dropoff:            r.Dropoff,
		EstimatedDistanceM: r.EstimatedDistanceM,
		EstimatedDurationS: r.EstimatedDurationS,
		EstimatedFare:      r.EstimatedFare.String(),
		FinalFare:          finalFare,
		Currency:           r.Currency,
		PaymentMethod:      r.PaymentMethod,
		Status:             r.Status,
		RequestedAt:        r.RequestedAt,
		AssignedAt:         r.AssignedAt,
		ArrivedAt:          r.ArrivedAt,
		StartedAt:          r.StartedAt,
		CompletedAt:        r.CompletedAt,
		CancelledAt:        r.CancelledAt,
		CancellationReason: r.CancellationReason,
		Version:            r.Version,
	}
}
