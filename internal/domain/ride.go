package domain

import "time"

type PaymentMethod string

const (
	PaymentCash PaymentMethod = "CASH"
	PaymentCard PaymentMethod = "CARD"
)

type Ride struct {
	ID                 string
	PassengerID        string
	DriverID           *string
	VehicleID          *string
	QuoteID            string
	VehicleType        string
	Pickup             GeoPoint
	Dropoff            GeoPoint
	EstimatedDistanceM int64
	EstimatedDurationS int64
	EstimatedFare      Money
	FinalFare          *Money
	Currency           string
	PaymentMethod      PaymentMethod
	Status             RideStatus
	RequestedAt        time.Time
	AssignedAt         *time.Time
	ArrivedAt          *time.Time
	StartedAt          *time.Time
	CompletedAt        *time.Time
	CancelledAt        *time.Time
	CancellationReason *string
	Version            int
}

func (r Ride) CanBeCancelled() bool {
	return r.Status.CanTransitionTo(RideCancelled)
}

func (r Ride) BelongsToPassenger(id string) bool {
	return r.PassengerID == id
}

func (r Ride) AssignedToDriver(id string) bool {
	return r.DriverID != nil && *r.DriverID == id
}
