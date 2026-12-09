package usecase

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hopon-ride-service/internal/application/ports"
	"hopon-ride-service/internal/domain"
	"log/slog"
	"math/rand/v2"
	"sync"
	"time"
)

type DispatchWorkerConfig struct {
	PollInterval, ReconcileInterval, RequestTimeout, LeaseDuration, SearchTimeout, RetryBase, RetryMax time.Duration
	BatchSize, MaxAttempts                                                                             int
}

func DefaultDispatchWorkerConfig() DispatchWorkerConfig {
	return DispatchWorkerConfig{
		PollInterval: 2 * time.Second, ReconcileInterval: 10 * time.Second,
		RequestTimeout: 8 * time.Second, LeaseDuration: 120 * time.Second,
		SearchTimeout: 90 * time.Second, RetryBase: 2 * time.Second, RetryMax: 60 * time.Second,
		BatchSize: 10, MaxAttempts: 12,
	}
}
func (c DispatchWorkerConfig) Validate() error {
	if c.PollInterval <= 0 || c.ReconcileInterval <= 0 || c.RequestTimeout <= 0 || c.SearchTimeout <= 0 || c.RetryBase <= 0 || c.RetryMax < c.RetryBase || c.BatchSize < 1 || c.BatchSize > 1000 || c.MaxAttempts < 1 || c.MaxAttempts > 1000 || c.LeaseDuration < c.RequestTimeout+10*time.Second {
		return fmt.Errorf("invalid dispatch worker configuration (lease must exceed request timeout by 10s)")
	}
	return nil
}

type DispatchWorker struct {
	Outbox   ports.OutboxRepository
	Rides    ports.RideRepository
	Matching ports.DispatchMatchingClient
	Logger   *slog.Logger
	Config   DispatchWorkerConfig
}

func NewDispatchWorker(o ports.OutboxRepository, r ports.RideRepository, m ports.DispatchMatchingClient, l *slog.Logger, c DispatchWorkerConfig) *DispatchWorker {
	if l == nil {
		l = slog.Default()
	}
	return &DispatchWorker{Outbox: o, Rides: r, Matching: m, Logger: l, Config: c}
}
func (w *DispatchWorker) validate() error {
	if w.Outbox == nil || w.Rides == nil || w.Matching == nil {
		return fmt.Errorf("outbox, rides and matching are required")
	}
	return w.Config.Validate()
}
func (w *DispatchWorker) Run(ctx context.Context) error {
	if err := w.validate(); err != nil {
		return err
	}
	var wg sync.WaitGroup
	// Independent loops keep deadline recovery responsive during slow delivery.
	for _, loop := range []struct {
		interval time.Duration
		run      func(context.Context) error
	}{{w.Config.PollInterval, w.ProcessOnce}, {w.Config.ReconcileInterval, w.ReconcileOnce}} {
		wg.Add(1)
		go func(interval time.Duration, run func(context.Context) error) {
			defer wg.Done()
			ticker := time.NewTicker(interval)
			defer ticker.Stop()
			for {
				if ctx.Err() != nil {
					return
				}
				if err := run(ctx); err != nil && ctx.Err() == nil {
					w.Logger.Error("dispatch worker operation failed", "error", err)
				}
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
				}
			}
		}(loop.interval, loop.run)
	}
	w.Logger.Info("dispatch worker started")
	wg.Wait()
	return nil
}
func (w *DispatchWorker) ProcessOnce(ctx context.Context) error {
	if err := w.validate(); err != nil {
		return err
	}
	var result error
	// Claim just before processing so no local batch waits while leases expire.
	for i := 0; i < w.Config.BatchSize; i++ {
		if err := ctx.Err(); err != nil {
			return errors.Join(result, err)
		}
		events, err := w.Outbox.ClaimPending(ctx, 1, w.Config.LeaseDuration)
		if err != nil {
			return errors.Join(result, err)
		}
		if len(events) == 0 {
			break
		}
		if err := w.processEvent(ctx, events[0]); err != nil {
			result = errors.Join(result, err)
		}
	}
	return result
}

type permanentEventError struct{ message string }

func (e permanentEventError) Error() string   { return e.message }
func (e permanentEventError) Temporary() bool { return false }
func permanentDispatchError(err error) bool {
	var e interface{ Temporary() bool }
	return errors.As(err, &e) && !e.Temporary()
}
func (w *DispatchWorker) executeEvent(ctx context.Context, e domain.OutboxEvent) error {
	switch e.EventType {
	case domain.RideDispatchRequested:
		ride, err := w.Rides.GetByID(ctx, e.RideID)
		if err != nil {
			return err
		}
		if ride.Status != domain.RideSearching || !time.Now().Before(ride.RequestedAt.Add(w.Config.SearchTimeout)) {
			return nil
		}
		var request ports.MatchRequest
		if json.Unmarshal(e.Payload, &request) != nil || request.RideID != ride.ID || request.VehicleType != ride.VehicleType || request.Pickup != ride.Pickup {
			return permanentEventError{"invalid dispatch payload"}
		}
		return w.Matching.RequestMatch(ctx, request)
	case domain.RideDispatchCancelled:
		var payload struct {
			RideID string `json:"ride_id"`
		}
		if json.Unmarshal(e.Payload, &payload) != nil || payload.RideID != e.RideID {
			return permanentEventError{"invalid cancellation payload"}
		}
		ride, err := w.Rides.GetByID(ctx, e.RideID)
		if err != nil {
			return err
		}
		if ride.Status != domain.RideCancelled && ride.Status != domain.RideNoDriverFound {
			return permanentEventError{"cancellation event for nonterminal ride"}
		}
		return w.Matching.CancelMatch(ctx, e.RideID)
	default:
		return permanentEventError{"unsupported outbox event"}
	}
}
func (w *DispatchWorker) processEvent(ctx context.Context, e domain.OutboxEvent) error {
	var err error
	// Count claims including crashes before HTTP; repeated restarts cannot bypass the bound.
	if e.Attempts > w.Config.MaxAttempts {
		err = permanentEventError{"maximum delivery attempts exceeded"}
	} else {
		requestCtx, cancel := context.WithTimeout(ctx, w.Config.RequestTimeout)
		err = w.executeEvent(requestCtx, e)
		cancel()
	}
	saveCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err == nil {
		return w.Outbox.MarkDelivered(saveCtx, e.ID, e.LockToken)
	}
	// Controlled diagnostics avoid persisting transport URLs, bodies or credentials.
	message := "temporary dispatch failure"
	var status interface{ HTTPStatus() int }
	if errors.As(err, &status) {
		message = fmt.Sprintf("upstream HTTP %d", status.HTTPStatus())
	}
	var invalid permanentEventError
	if errors.As(err, &invalid) {
		message = invalid.message
	}
	if permanentDispatchError(err) || e.Attempts >= w.Config.MaxAttempts {
		w.Logger.Error("outbox event dead-lettered", "event_id", e.ID, "ride_id", e.RideID, "attempts", e.Attempts, "reason", message)
		return w.Outbox.MarkDead(saveCtx, e.ID, e.LockToken, message)
	}
	return w.Outbox.Retry(saveCtx, e.ID, e.LockToken, time.Now().UTC().Add(w.retryDelay(e.Attempts)), message)
}
func (w *DispatchWorker) retryDelay(attempt int) time.Duration {
	delay := w.Config.RetryBase
	for i := 1; i < attempt; i++ {
		if delay > w.Config.RetryMax/2 {
			delay = w.Config.RetryMax
			break
		}
		delay *= 2
	}
	if delay > w.Config.RetryMax {
		delay = w.Config.RetryMax
	}
	half := delay / 2
	if half == 0 {
		return delay
	}
	return half + time.Duration(rand.Int64N(int64(delay-half)))
}
func (w *DispatchWorker) ReconcileOnce(ctx context.Context) error {
	if err := w.validate(); err != nil {
		return err
	}
	ids, err := w.Outbox.ListExpiredSearchingRides(ctx, time.Now().UTC().Add(-w.Config.SearchTimeout), 100)
	if err != nil {
		return err
	}
	var result error
	for _, id := range ids {
		if ctx.Err() != nil {
			return errors.Join(result, ctx.Err())
		}
		_, err := w.Rides.Transition(ctx, id, domain.RideSearching, domain.RideNoDriverFound, "ride-dispatch-reconciler", nil, nil)
		if err != nil && !errors.Is(err, domain.ErrConflict) && !errors.Is(err, domain.ErrInvalidTransition) && !errors.Is(err, domain.ErrNotFound) {
			result = errors.Join(result, fmt.Errorf("expire ride %s: %w", id, err))
		}
	}
	return result
}
