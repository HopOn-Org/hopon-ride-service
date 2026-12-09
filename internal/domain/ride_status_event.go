package domain

import "time"

type RideEventDeliveryStatus string

const (
	RideEventPending    RideEventDeliveryStatus = "PENDING"
	RideEventProcessing RideEventDeliveryStatus = "PROCESSING"
	RideEventDelivered  RideEventDeliveryStatus = "DELIVERED"
)

type RideStatusEvent struct {
	ID             string
	RideID         string
	RideVersion    int
	PreviousStatus *string
	Status         RideStatus
	DeliveryStatus RideEventDeliveryStatus
	Attempts       int
	LockToken      string
	NextAttemptAt  time.Time
	CreatedAt      time.Time
}
type RideStatusMessage struct {
	Type           string     `json:"type"`
	RideID         string     `json:"ride_id"`
	Version        int        `json:"version"`
	PreviousStatus *string    `json:"previous_status,omitempty"`
	Status         RideStatus `json:"status"`
	OccurredAt     time.Time  `json:"occurred_at"`
}

func (e RideStatusEvent) Message() RideStatusMessage {
	return RideStatusMessage{Type: "ride.status.changed", RideID: e.RideID, Version: e.RideVersion, PreviousStatus: e.PreviousStatus, Status: e.Status, OccurredAt: e.CreatedAt}
}
