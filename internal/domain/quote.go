package domain

import "time"

type RouteInfo struct {
	DistanceMeters  int64
	DurationSeconds int64
	EncodedPolyline string
}

type QuoteFare struct {
	VehicleType    string
	PricingRuleID  string
	PricingVersion int
	EstimatedFare  Money
}

type Quote struct {
	ID          string
	PassengerID string
	Pickup      GeoPoint
	Dropoff     GeoPoint
	Route       RouteInfo
	Currency    string
	Fares       []QuoteFare
	ExpiresAt   time.Time
	CreatedAt   time.Time
}

func (q Quote) IsExpired(now time.Time) bool {
	return !now.Before(q.ExpiresAt)
}

func (q Quote) FareFor(
	vehicleType string,
) (QuoteFare, bool) {
	for _, fare := range q.Fares {
		if fare.VehicleType == vehicleType {
			return fare, true
		}
	}

	return QuoteFare{}, false
}
