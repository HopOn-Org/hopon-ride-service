package domain

import (
	"encoding/json"
	"time"
)

type OutboxStatus string

const (
	OutboxPending         OutboxStatus = "PENDING"
	OutboxProcessing      OutboxStatus = "PROCESSING"
	OutboxDelivered       OutboxStatus = "DELIVERED"
	OutboxDead            OutboxStatus = "DEAD"
	RideDispatchRequested              = "ride.dispatch.requested"
	RideDispatchCancelled              = "ride.dispatch.cancelled"
)

// DispatchPayload is durable event data, independent of the matching HTTP DTO.
type DispatchPayload struct {
	RideID      string   `json:"ride_id"`
	VehicleType string   `json:"vehicle_type"`
	Pickup      GeoPoint `json:"pickup"`
	Dropoff     GeoPoint `json:"dropoff"`
}

type OutboxEvent struct {
	ID            string
	RideID        string
	EventType     string
	Payload       json.RawMessage
	Status        OutboxStatus
	Attempts      int
	NextAttemptAt time.Time
	LockedUntil   *time.Time
	LockToken     string
	LastError     *string
	CreatedAt     time.Time
	DeliveredAt   *time.Time
}
