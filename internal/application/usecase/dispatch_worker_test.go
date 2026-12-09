package usecase

import (
	"context"
	"errors"
	"hopon-ride-service/internal/application/ports"
	"hopon-ride-service/internal/domain"
	"io"
	"log/slog"
	"testing"
	"time"
)

type workerOutbox struct {
	ports.OutboxRepository
	events                   []domain.OutboxEvent
	delivered, retries, dead int
	next                     time.Time
	expired                  []string
	saveErr                  error
}

func (o *workerOutbox) ClaimPending(context.Context, int, time.Duration) ([]domain.OutboxEvent, error) {
	if len(o.events) == 0 {
		return nil, nil
	}
	e := o.events[0]
	o.events = o.events[1:]
	return []domain.OutboxEvent{e}, nil
}
func (o *workerOutbox) MarkDelivered(context.Context, string, string) error {
	o.delivered++
	return o.saveErr
}
func (o *workerOutbox) Retry(_ context.Context, _, _ string, next time.Time, _ string) error {
	o.retries++
	o.next = next
	return o.saveErr
}
func (o *workerOutbox) MarkDead(context.Context, string, string, string) error {
	o.dead++
	return o.saveErr
}
func (o *workerOutbox) ListExpiredSearchingRides(context.Context, time.Time, int) ([]string, error) {
	return o.expired, nil
}

type workerRides struct {
	ports.RideRepository
	ride          domain.Ride
	transitionErr error
}

func (r *workerRides) GetByID(context.Context, string) (domain.Ride, error) { return r.ride, nil }
func (r *workerRides) Transition(_ context.Context, _ string, expected, next domain.RideStatus, _ string, _ *string, _ *domain.Money) (domain.Ride, error) {
	if r.transitionErr != nil {
		return domain.Ride{}, r.transitionErr
	}
	if r.ride.Status != expected {
		return domain.Ride{}, domain.ErrConflict
	}
	r.ride.Status = next
	return r.ride, nil
}

type workerMatching struct {
	calls, cancels int
	err            error
	timeout        bool
}

func (m *workerMatching) RequestMatch(ctx context.Context, _ ports.MatchRequest) error {
	m.calls++
	if m.timeout {
		<-ctx.Done()
		return ctx.Err()
	}
	return m.err
}
func (m *workerMatching) CancelMatch(context.Context, string) error { m.cancels++; return m.err }

type workerHTTPError int

func (e workerHTTPError) Error() string   { return "HTTP failure" }
func (e workerHTTPError) Temporary() bool { return e == 429 || e == 408 || e >= 500 }

func TestDispatchWorkerDeliveryPolicy(t *testing.T) {
	for _, tc := range []struct {
		name                                     string
		status                                   domain.RideStatus
		eventType                                string
		payload                                  string
		attempt                                  int
		err                                      error
		expired, timeout                         bool
		calls, cancels, delivered, retries, dead int
	}{
		{name: "accepted", calls: 1, delivered: 1},
		{name: "network retry", err: errors.New("connection lost"), calls: 1, retries: 1},
		{name: "server retry", err: workerHTTPError(503), calls: 1, retries: 1},
		{name: "rate limited", err: workerHTTPError(429), calls: 1, retries: 1},
		{name: "unauthorized", err: workerHTTPError(401), calls: 1, dead: 1},
		{name: "forbidden", err: workerHTTPError(403), calls: 1, dead: 1},
		{name: "attempt limit", attempt: 12, err: errors.New("offline"), calls: 1, dead: 1},
		{name: "crash attempt limit", attempt: 13, dead: 1},
		{name: "cancelled stale dispatch", status: domain.RideCancelled, delivered: 1},
		{name: "assigned stale dispatch", status: domain.RideDriverAssigned, delivered: 1},
		{name: "deadline", expired: true, delivered: 1},
		{name: "malformed", payload: "{", dead: 1},
		{name: "mismatched", payload: `{"ride_id":"other"}`, dead: 1},
		{name: "unknown", eventType: "other", dead: 1},
		{name: "cancel", eventType: domain.RideDispatchCancelled, status: domain.RideCancelled, payload: `{"ride_id":"ride"}`, cancels: 1, delivered: 1},
		{name: "cancel retry", eventType: domain.RideDispatchCancelled, status: domain.RideNoDriverFound, payload: `{"ride_id":"ride"}`, err: workerHTTPError(500), cancels: 1, retries: 1},
		{name: "request deadline", timeout: true, calls: 1, retries: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.status == "" {
				tc.status = domain.RideSearching
			}
			if tc.eventType == "" {
				tc.eventType = domain.RideDispatchRequested
			}
			if tc.payload == "" {
				tc.payload = `{"ride_id":"ride","vehicle_type":"MINI","pickup":{"latitude":6.9,"longitude":79.8}}`
			}
			if tc.attempt == 0 {
				tc.attempt = 1
			}
			ride := domain.Ride{ID: "ride", Status: tc.status, VehicleType: "MINI", Pickup: domain.GeoPoint{Latitude: 6.9, Longitude: 79.8}, RequestedAt: time.Now()}
			if tc.expired {
				ride.RequestedAt = time.Now().Add(-time.Hour)
			}
			o := &workerOutbox{events: []domain.OutboxEvent{{ID: "event", RideID: "ride", EventType: tc.eventType, Payload: []byte(tc.payload), Attempts: tc.attempt, LockToken: "lock"}}}
			m := &workerMatching{err: tc.err, timeout: tc.timeout}
			cfg := DefaultDispatchWorkerConfig()
			cfg.RequestTimeout = 10 * time.Millisecond
			w := NewDispatchWorker(o, &workerRides{ride: ride}, m, slog.New(slog.NewTextHandler(io.Discard, nil)), cfg)
			before := time.Now()
			if err := w.ProcessOnce(context.Background()); err != nil {
				t.Fatal(err)
			}
			if m.calls != tc.calls || m.cancels != tc.cancels || o.delivered != tc.delivered || o.retries != tc.retries || o.dead != tc.dead {
				t.Fatalf("calls=%d cancel=%d delivered=%d retry=%d dead=%d", m.calls, m.cancels, o.delivered, o.retries, o.dead)
			}
			if o.retries > 0 && (o.next.Before(before.Add(time.Second)) || o.next.After(time.Now().Add(2*time.Second))) {
				t.Fatalf("invalid retry schedule: %v", o.next)
			}
		})
	}
}
func TestDispatchWorkerRecoveryAndErrors(t *testing.T) {
	o := &workerOutbox{expired: []string{"ride"}}
	r := &workerRides{ride: domain.Ride{ID: "ride", Status: domain.RideSearching}}
	w := NewDispatchWorker(o, r, &workerMatching{}, nil, DefaultDispatchWorkerConfig())
	if err := w.ReconcileOnce(context.Background()); err != nil || r.ride.Status != domain.RideNoDriverFound {
		t.Fatal(err)
	}
	r.transitionErr = domain.ErrConflict
	if err := w.ReconcileOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	r.transitionErr = errors.New("database offline")
	if err := w.ReconcileOnce(context.Background()); err == nil {
		t.Fatal("lost reconciliation error")
	}
	o.events = []domain.OutboxEvent{{ID: "event", RideID: "ride", EventType: domain.RideDispatchRequested}}
	o.saveErr = domain.ErrConflict
	if err := w.ProcessOnce(context.Background()); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("lost lease error: %v", err)
	}
	for attempt := 1; attempt < 100; attempt++ {
		delay := w.retryDelay(attempt)
		if delay <= 0 || delay > w.Config.RetryMax {
			t.Fatalf("retry bound: %v", delay)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := w.Run(ctx); err != nil {
		t.Fatal(err)
	}
	w.Config.LeaseDuration = time.Second
	if err := w.Run(context.Background()); err == nil {
		t.Fatal("invalid lease accepted")
	}
}

func TestDispatchBackoffWindows(t *testing.T) {
	w := &DispatchWorker{Config: DefaultDispatchWorkerConfig()}
	for attempt, ceiling := range []time.Duration{2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second, 32 * time.Second, 60 * time.Second, 60 * time.Second} {
		delay := w.retryDelay(attempt + 1)
		if delay < ceiling/2 || delay > ceiling {
			t.Fatalf("attempt %d: delay %s outside [%s,%s]", attempt+1, delay, ceiling/2, ceiling)
		}
	}
	w.Config.RetryBase = time.Nanosecond
	w.Config.RetryMax = time.Nanosecond
	if w.retryDelay(1) != time.Nanosecond {
		t.Fatal("subnanosecond retry")
	}
}
