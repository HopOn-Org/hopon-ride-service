package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"hopon-ride-service/internal/adapters/outbound/matching"
	"hopon-ride-service/internal/application/ports"
	"hopon-ride-service/internal/application/usecase"
	"hopon-ride-service/internal/domain"
)

func testDispatchRecovery(t *testing.T, pool *pgxpool.Pool, fixture func(string) (domain.Ride, domain.OutboxEvent)) {
	ctx := context.Background()
	outbox := NewOutboxRepository(pool)
	rides := NewRideRepository(pool)
	exec := func(t *testing.T, sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	// Settle unrelated events from the atomic-creation tests.
	settle := func(t *testing.T) {
		exec(t, `UPDATE ride_outbox_events SET status='DELIVERED',lock_token=NULL,locked_until=NULL`)
	}
	makeRide := func(t *testing.T) (domain.Ride, domain.OutboxEvent) {
		t.Helper()
		settle(t)
		r, e := fixture(uuid.NewString())
		if err := rides.CreateWithDispatch(ctx, r, e); err != nil {
			t.Fatal(err)
		}
		return r, e
	}
	state := func(t *testing.T, id string, want domain.OutboxStatus) {
		t.Helper()
		var status domain.OutboxStatus
		if err := pool.QueryRow(ctx, `SELECT status FROM ride_outbox_events WHERE id=$1`, id).Scan(&status); err != nil {
			t.Fatal(err)
		}
		if status != want {
			t.Fatalf("event %s status=%s want=%s", id, status, want)
		}
	}
	var responseCode atomic.Int32
	responseCode.Store(202)
	var calls, cancels atomic.Int32
	var loseResponse atomic.Bool
	logicalDispatches := map[string]bool{}
	var logicalMu sync.Mutex
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			json.NewEncoder(w).Encode(map[string]any{"access_token": "test-token", "token_type": "Bearer", "expires_in": 300})
			return
		}
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Error("missing service auth")
			w.WriteHeader(401)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/cancel") {
			cancels.Add(1)
			w.WriteHeader(int(responseCode.Load()))
			return
		}
		var request ports.MatchRequest
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&request); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		if r.Header.Get("Idempotency-Key") != request.RideID {
			t.Error("unstable idempotency key")
		}
		calls.Add(1)
		if responseCode.Load() == 202 {
			logicalMu.Lock()
			logicalDispatches[request.RideID] = true
			logicalMu.Unlock()
		}
		if loseResponse.Swap(false) {
			conn, _, err := w.(http.Hijacker).Hijack()
			if err == nil {
				conn.Close()
			}
			return
		}
		w.WriteHeader(int(responseCode.Load()))
	}))
	defer server.Close()
	client := matching.NewServiceClient(server.URL, server.URL+"/token", "ride", "secret")
	// A fresh connection makes the lost response visible to the worker rather
	// than transparently replaying an idempotent request inside net/http.
	client.HTTP.Transport = &http.Transport{DisableKeepAlives: true}
	defer client.HTTP.CloseIdleConnections()
	cfg := usecase.DefaultDispatchWorkerConfig()
	cfg.BatchSize = 10
	worker := usecase.NewDispatchWorker(outbox, rides, client, slog.New(slog.NewTextHandler(io.Discard, nil)), cfg)

	t.Run("HTTP retry and restart", func(t *testing.T) {
		_, event := makeRide(t)
		responseCode.Store(503)
		if err := worker.ProcessOnce(ctx); err != nil {
			t.Fatal(err)
		}
		state(t, event.ID, domain.OutboxPending)
		var attempts int
		var due time.Time
		if err := pool.QueryRow(ctx, `SELECT attempts,next_attempt_at FROM ride_outbox_events WHERE id=$1`, event.ID).Scan(&attempts, &due); err != nil {
			t.Fatal(err)
		}
		if attempts != 1 || !due.After(time.Now()) {
			t.Fatal("failure not backed off")
		}
		responseCode.Store(202)
		exec(t, `UPDATE ride_outbox_events SET next_attempt_at=NOW() WHERE id=$1`, event.ID)
		restarted := usecase.NewDispatchWorker(NewOutboxRepository(pool), NewRideRepository(pool), client, nil, cfg)
		if err := restarted.ProcessOnce(ctx); err != nil {
			t.Fatal(err)
		}
		state(t, event.ID, domain.OutboxDelivered)
	})
	t.Run("accepted response lost and duplicate delivery", func(t *testing.T) {
		ride, event := makeRide(t)
		loseResponse.Store(true)
		before := calls.Load()
		if err := worker.ProcessOnce(ctx); err != nil {
			t.Fatal(err)
		}
		state(t, event.ID, domain.OutboxPending)
		exec(t, `UPDATE ride_outbox_events SET next_attempt_at=NOW() WHERE id=$1`, event.ID)
		if err := worker.ProcessOnce(ctx); err != nil {
			t.Fatal(err)
		}
		state(t, event.ID, domain.OutboxDelivered)
		logicalMu.Lock()
		accepted := logicalDispatches[ride.ID]
		logicalMu.Unlock()
		if !accepted || calls.Load() != before+2 {
			t.Fatal("lost response not retried with same ride")
		}
	})
	t.Run("concurrent claims and fencing", func(t *testing.T) {
		_, event := makeRide(t)
		var wg sync.WaitGroup
		results := make(chan []domain.OutboxEvent, 2)
		failures := make(chan error, 2)
		for i := 0; i < 2; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				events, err := NewOutboxRepository(pool).ClaimPending(ctx, 1, time.Minute)
				results <- events
				failures <- err
			}()
		}
		wg.Wait()
		close(results)
		close(failures)
		for err := range failures {
			if err != nil {
				t.Fatal(err)
			}
		}
		var claimed []domain.OutboxEvent
		for events := range results {
			claimed = append(claimed, events...)
		}
		if len(claimed) != 1 {
			t.Fatalf("claims=%d", len(claimed))
		}
		old := claimed[0]
		exec(t, `UPDATE ride_outbox_events SET locked_until=NOW()-INTERVAL '1 second' WHERE id=$1`, event.ID)
		if err := outbox.MarkDelivered(ctx, event.ID, old.LockToken); !errors.Is(err, domain.ErrConflict) {
			t.Fatal("expired acknowledgement accepted", err)
		}
		reclaimed, err := NewOutboxRepository(pool).ClaimPending(ctx, 1, time.Minute)
		if err != nil || len(reclaimed) != 1 {
			t.Fatal("restart reclaim", err)
		}
		current := reclaimed[0]
		if current.LockToken == old.LockToken || current.Attempts != 2 {
			t.Fatal("lease not fenced")
		}
		for _, save := range []func() error{
			func() error { return outbox.MarkDelivered(ctx, event.ID, old.LockToken) },
			func() error { return outbox.Retry(ctx, event.ID, old.LockToken, time.Now(), "stale") },
			func() error { return outbox.MarkDead(ctx, event.ID, old.LockToken, "stale") },
		} {
			if err := save(); !errors.Is(err, domain.ErrConflict) {
				t.Fatal("stale owner mutation accepted", err)
			}
		}
		if err := outbox.MarkDelivered(ctx, event.ID, current.LockToken); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("permanent failure and administrative recovery", func(t *testing.T) {
		_, event := makeRide(t)
		responseCode.Store(403)
		if err := worker.ProcessOnce(ctx); err != nil {
			t.Fatal(err)
		}
		state(t, event.ID, domain.OutboxDead)
		responseCode.Store(202)
		if err := outbox.RequeueDead(ctx, event.ID); err != nil {
			t.Fatal(err)
		}
		if err := worker.ProcessOnce(ctx); err != nil {
			t.Fatal(err)
		}
		state(t, event.ID, domain.OutboxDelivered)
	})
	t.Run("crash attempt bound", func(t *testing.T) {
		_, event := makeRide(t)
		exec(t, `UPDATE ride_outbox_events SET status='PROCESSING',lock_token=gen_random_uuid(),locked_until=NOW()-INTERVAL '1 second',attempts=$2 WHERE id=$1`, event.ID, cfg.MaxAttempts)
		before := calls.Load()
		if err := worker.ProcessOnce(ctx); err != nil {
			t.Fatal(err)
		}
		state(t, event.ID, domain.OutboxDead)
		if before != calls.Load() {
			t.Fatal("exhausted crash lease sent HTTP")
		}
	})
	t.Run("cancel transition is atomic and skips stale dispatch", func(t *testing.T) {
		ride, event := makeRide(t)
		exec(t, `ALTER TABLE ride_outbox_events ADD CONSTRAINT test_cancel_failure CHECK (event_type <> 'ride.dispatch.cancelled') NOT VALID`)
		if _, err := rides.Transition(ctx, ride.ID, domain.RideSearching, domain.RideCancelled, ride.PassengerID, nil, nil); err == nil {
			t.Fatal("expected cancel event failure")
		}
		current, err := rides.GetByID(ctx, ride.ID)
		if err != nil || current.Status != domain.RideSearching {
			t.Fatal("cancellation failed to roll back", err)
		}
		var history int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM ride_status_history WHERE ride_id=$1`, ride.ID).Scan(&history); err != nil || history != 1 {
			t.Fatal("history rollback", err)
		}
		exec(t, `ALTER TABLE ride_outbox_events DROP CONSTRAINT test_cancel_failure`)
		if _, err := rides.Transition(ctx, ride.ID, domain.RideSearching, domain.RideCancelled, ride.PassengerID, nil, nil); err != nil {
			t.Fatal(err)
		}
		before := calls.Load()
		beforeCancel := cancels.Load()
		responseCode.Store(503)
		if err := worker.ProcessOnce(ctx); err != nil {
			t.Fatal(err)
		}
		state(t, event.ID, domain.OutboxDelivered)
		if calls.Load() != before || cancels.Load() != beforeCancel+1 {
			t.Fatal("stale dispatch sent or cancellation missing")
		}
		exec(t, `UPDATE ride_outbox_events SET next_attempt_at=NOW() WHERE ride_id=$1 AND event_type=$2`, ride.ID, domain.RideDispatchCancelled)
		responseCode.Store(202)
		if err := worker.ProcessOnce(ctx); err != nil {
			t.Fatal(err)
		}
		var status string
		if err := pool.QueryRow(ctx, `SELECT status FROM ride_outbox_events WHERE ride_id=$1 AND event_type=$2`, ride.ID, domain.RideDispatchCancelled).Scan(&status); err != nil || status != "DELIVERED" {
			t.Fatal("cancellation retry", err)
		}
	})
	t.Run("deadline reconciliation and late assignment", func(t *testing.T) {
		ride, event := makeRide(t)
		exec(t, `UPDATE rides SET requested_at=NOW()-INTERVAL '5 minutes' WHERE id=$1`, ride.ID)
		if _, err := rides.AssignDriver(ctx, ride.ID, uuid.NewString(), uuid.NewString()); !errors.Is(err, domain.ErrConflict) {
			t.Fatal("late assignment accepted", err)
		}
		before := calls.Load()
		if err := worker.ProcessOnce(ctx); err != nil {
			t.Fatal(err)
		}
		state(t, event.ID, domain.OutboxDelivered)
		if calls.Load() != before {
			t.Fatal("expired search dispatched")
		}
		if err := worker.ReconcileOnce(ctx); err != nil {
			t.Fatal(err)
		}
		current, err := rides.GetByID(ctx, ride.ID)
		if err != nil || current.Status != domain.RideNoDriverFound {
			t.Fatal("search did not expire", err)
		}
		var count int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM ride_outbox_events WHERE ride_id=$1 AND event_type=$2`, ride.ID, domain.RideDispatchCancelled).Scan(&count); err != nil || count != 1 {
			t.Fatal("timeout cancellation not queued", err)
		}
		if err := worker.ReconcileOnce(ctx); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("assignment cancellation race", func(t *testing.T) {
		ride, _ := makeRide(t)
		results := make(chan error, 2)
		start := make(chan struct{})
		driver, vehicle := uuid.NewString(), uuid.NewString()
		go func() { <-start; _, err := rides.AssignDriver(ctx, ride.ID, driver, vehicle); results <- err }()
		go func() {
			<-start
			_, err := rides.Transition(ctx, ride.ID, domain.RideSearching, domain.RideCancelled, ride.PassengerID, nil, nil)
			results <- err
		}()
		close(start)
		successes := 0
		for i := 0; i < 2; i++ {
			err := <-results
			if err == nil {
				successes++
			} else if !errors.Is(err, domain.ErrConflict) {
				t.Fatal(err)
			}
		}
		if successes != 1 {
			t.Fatal("race produced multiple winners")
		}
		current, err := rides.GetByID(ctx, ride.ID)
		if err != nil {
			t.Fatal(err)
		}
		var history, cancelCount int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM ride_status_history WHERE ride_id=$1`, ride.ID).Scan(&history); err != nil || history != 2 {
			t.Fatal("race history", err)
		}
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM ride_outbox_events WHERE ride_id=$1 AND event_type=$2`, ride.ID, domain.RideDispatchCancelled).Scan(&cancelCount); err != nil {
			t.Fatal(err)
		}
		if current.Status == domain.RideCancelled && (current.DriverID != nil || cancelCount != 1) {
			t.Fatal("invalid cancelled result")
		}
		if current.Status == domain.RideDriverAssigned && (current.DriverID == nil || cancelCount != 0) {
			t.Fatal("invalid assignment result")
		}
		if current.Status == domain.RideDriverAssigned {
			service := &usecase.Service{Rides: rides}
			if _, err := service.AssignDriver(ctx, ride.ID, driver, vehicle); err != nil {
				t.Fatal("duplicate assignment failed", err)
			}
		}
	})
	t.Run("concurrent same quote booking", func(t *testing.T) {
		settle(t)
		template, _ := fixture(uuid.NewString())
		service := &usecase.Service{Rides: rides, Quotes: NewQuoteRepository(pool)}
		type outcome struct {
			ride domain.Ride
			err  error
		}
		results := make(chan outcome, 2)
		start := make(chan struct{})
		for i := 0; i < 2; i++ {
			go func() {
				<-start
				r, err := service.CreateRide(ctx, template.PassengerID, template.QuoteID, "MINI", domain.PaymentCash)
				results <- outcome{r, err}
			}()
		}
		close(start)
		first, second := <-results, <-results
		if first.err != nil || second.err != nil || first.ride.ID != second.ride.ID {
			t.Fatalf("idempotency failed: %v %v", first.err, second.err)
		}
		var count int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM ride_outbox_events WHERE ride_id=$1`, first.ride.ID).Scan(&count); err != nil || count != 1 {
			t.Fatal("duplicate booking events", err)
		}
		exec(t, `UPDATE ride_quotes SET expires_at=NOW()-INTERVAL '1 second',created_at=NOW()-INTERVAL '1 hour' WHERE id=$1`, template.QuoteID)
		again, err := service.CreateRide(ctx, template.PassengerID, template.QuoteID, "MINI", domain.PaymentCash)
		if err != nil || again.ID != first.ride.ID {
			t.Fatal("retry after quote expiry", err)
		}
		if _, err := service.CreateRide(ctx, template.PassengerID, template.QuoteID, "CAR", domain.PaymentCash); !errors.Is(err, domain.ErrQuoteUsed) {
			t.Fatal("changed booking reused quote", err)
		}
		if _, err := service.CreateRide(ctx, uuid.NewString(), template.QuoteID, "MINI", domain.PaymentCash); !errors.Is(err, domain.ErrNotFound) {
			t.Fatal("another passenger retrieved booking", err)
		}
	})
}
