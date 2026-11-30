package ports

import "context"

type RideEvent struct {
	EventID   string         `json:"event_id"`
	EventType string         `json:"event_type"`
	RideID    string         `json:"ride_id"`
	Payload   map[string]any `json:"payload"`
}

type EventPublisher interface {
	Publish(
		ctx context.Context,
		event RideEvent,
	) error
}
