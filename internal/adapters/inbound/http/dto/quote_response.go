package dto

import (
	"time"

	"hopon-ride-service/internal/domain"
)

type VehicleFareResponse struct {
	VehicleType   string `json:"vehicle_type"`
	EstimatedFare string `json:"estimated_fare"`
}

type RouteResponse struct {
	DistanceMeters  int64  `json:"distance_meters"`
	DurationSeconds int64  `json:"duration_seconds"`
	EncodedPolyline string `json:"encoded_polyline"`
}

type QuoteResponse struct {
	QuoteID   string                `json:"quote_id"`
	ExpiresAt time.Time             `json:"expires_at"`
	Route     RouteResponse         `json:"route"`
	Currency  string                `json:"currency"`
	Vehicles  []VehicleFareResponse `json:"vehicles"`
}

func ToQuoteResponse(q domain.Quote) QuoteResponse {
	vehicles := make(
		[]VehicleFareResponse,
		0,
		len(q.Fares),
	)

	for _, fare := range q.Fares {
		vehicles = append(
			vehicles,
			VehicleFareResponse{
				VehicleType:   fare.VehicleType,
				EstimatedFare: fare.EstimatedFare.String(),
			},
		)
	}

	return QuoteResponse{
		QuoteID:   q.ID,
		ExpiresAt: q.ExpiresAt,
		Currency:  q.Currency,
		Route: RouteResponse{
			DistanceMeters:  q.Route.DistanceMeters,
			DurationSeconds: q.Route.DurationSeconds,
			EncodedPolyline: q.Route.EncodedPolyline,
		},
		Vehicles: vehicles,
	}
}
