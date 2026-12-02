package messaging

import (
	"context"
	"encoding/json"
	"log/slog"

	"hopon-ride-service/internal/application/ports"
)

type LogPublisher struct {
	Logger *slog.Logger
}

func NewLogPublisher(
	logger *slog.Logger,
) *LogPublisher {
	return &LogPublisher{
		Logger: logger,
	}
}

func (p *LogPublisher) Publish(
	_ context.Context,
	event ports.RideEvent,
) error {
	data, err := json.Marshal(event)
	if err != nil {
		return err
	}

	p.Logger.Info(
		"ride event generated",
		"event", string(data),
	)

	return nil
}
