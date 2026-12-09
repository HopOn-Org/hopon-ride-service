package usecase

import (
	"context"
	"errors"
	"fmt"
	"hopon-ride-service/internal/application/ports"
	"hopon-ride-service/internal/domain"
	"log/slog"
	"time"
)

type RideEventWorkerConfig struct {
	PollInterval, PublishTimeout, LeaseDuration, RetryBase, RetryMax time.Duration
	BatchSize                                                        int
}

func DefaultRideEventWorkerConfig() RideEventWorkerConfig {
	return RideEventWorkerConfig{PollInterval: time.Second, PublishTimeout: 5 * time.Second, LeaseDuration: 180 * time.Second, RetryBase: 2 * time.Second, RetryMax: 60 * time.Second, BatchSize: 10}
}
func (c RideEventWorkerConfig) Validate() error {
	if c.PollInterval <= 0 || c.PublishTimeout <= 0 || c.LeaseDuration < c.PublishTimeout+10*time.Second || c.RetryBase <= 0 || c.RetryMax < c.RetryBase || c.BatchSize < 1 || c.BatchSize > 1000 {
		return fmt.Errorf("invalid ride event worker configuration")
	}
	return nil
}

type RideEventWorker struct {
	Repository ports.RideEventRepository
	Publisher  ports.RideEventPublisher
	Logger     *slog.Logger
	Config     RideEventWorkerConfig
}

func NewRideEventWorker(r ports.RideEventRepository, p ports.RideEventPublisher, l *slog.Logger, c RideEventWorkerConfig) *RideEventWorker {
	if l == nil {
		l = slog.Default()
	}
	return &RideEventWorker{Repository: r, Publisher: p, Logger: l, Config: c}
}
func (w *RideEventWorker) validate() error {
	if w.Repository == nil || w.Publisher == nil {
		return fmt.Errorf("ride event repository and publisher required")
	}
	return w.Config.Validate()
}
func (w *RideEventWorker) Run(ctx context.Context) error {
	if err := w.validate(); err != nil {
		return err
	}
	ticker := time.NewTicker(w.Config.PollInterval)
	defer ticker.Stop()
	w.Logger.Info("ride status event worker started")
	for {
		if ctx.Err() != nil {
			return nil
		}
		if err := w.ProcessOnce(ctx); err != nil && ctx.Err() == nil {
			w.Logger.Error("ride event processing failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}
func (w *RideEventWorker) ProcessOnce(ctx context.Context) error {
	if err := w.validate(); err != nil {
		return err
	}
	var result error
	// Claim as capacity becomes available so events never wait locally losing leases.
	for i := 0; i < w.Config.BatchSize; i++ {
		if ctx.Err() != nil {
			return errors.Join(result, ctx.Err())
		}
		events, err := w.Repository.ClaimPending(ctx, 1, w.Config.LeaseDuration)
		if err != nil {
			return errors.Join(result, err)
		}
		if len(events) == 0 {
			break
		}
		result = errors.Join(result, w.processEvent(ctx, events[0]))
	}
	return result
}
func (w *RideEventWorker) processEvent(ctx context.Context, e domain.RideStatusEvent) error {
	publishCtx, cancel := context.WithTimeout(ctx, w.Config.PublishTimeout)
	err := w.Publisher.PublishRideEvent(publishCtx, e.Message())
	cancel()
	saveCtx, saveCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer saveCancel()
	if err == nil {
		return w.Repository.MarkDelivered(saveCtx, e.ID, e.LockToken)
	}
	// Retry indefinitely; do not retain arbitrary transport diagnostics or credentials.
	w.Logger.Warn("ride event publish retry scheduled", "event_id", e.ID, "ride_id", e.RideID, "attempt", e.Attempts)
	return w.Repository.Retry(saveCtx, e.ID, e.LockToken, time.Now().UTC().Add(w.retryDelay(e.Attempts)), "ride event publication failed")
}
func (w *RideEventWorker) retryDelay(attempt int) time.Duration {
	delay := w.Config.RetryBase
	for i := 1; i < attempt; i++ {
		if delay > w.Config.RetryMax/2 {
			return w.Config.RetryMax
		}
		delay *= 2
	}
	if delay > w.Config.RetryMax {
		return w.Config.RetryMax
	}
	return delay
}
