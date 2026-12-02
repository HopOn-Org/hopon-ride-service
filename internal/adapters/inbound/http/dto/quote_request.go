package dto

import "hopon-ride-service/internal/domain"

type CreateQuoteRequest struct {
	Pickup  domain.GeoPoint `json:"pickup"`
	Dropoff domain.GeoPoint `json:"dropoff"`
}
