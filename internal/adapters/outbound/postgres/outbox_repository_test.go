package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"hopon-ride-service/internal/domain"
)

// Only an explicitly supplied test database is used, never the application's .env.
func TestTransactionalOutboxPostgres(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set TEST_DATABASE_URL to run PostgreSQL outbox integration tests")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	schema := "outbox_test_" + uuid.NewString()[:8]
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := admin.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
	}()
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	config.ConnConfig.RuntimeParams["search_path"] = schema + ",public"
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	for _, name := range []string{"000001_initial.up.sql", "000002_outbox.up.sql"} {
		sql, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "migrations", name))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, string(sql)); err != nil {
			t.Fatal(err)
		}
	}
	pricingID := uuid.NewString()
	if _, err := pool.Exec(ctx, `INSERT INTO pricing_rules (id, vehicle_type, version, base_fare_cents, per_km_cents, per_minute_cents, minimum_fare_cents) VALUES ($1, 'MINI', 999, 0, 0, 0, 0)`, pricingID); err != nil {
		t.Fatal(err)
	}
	fixture := func(passenger string) (domain.Ride, domain.OutboxEvent) {
		t.Helper()
		now := time.Now().UTC()
		ride := domain.Ride{ID: uuid.NewString(), PassengerID: passenger, QuoteID: uuid.NewString(), VehicleType: "MINI", Pickup: domain.GeoPoint{Latitude: 6.9, Longitude: 79.8}, Dropoff: domain.GeoPoint{Latitude: 6.8, Longitude: 79.9}, PaymentMethod: domain.PaymentCash, Status: domain.RideSearching, RequestedAt: now}
		quote := domain.Quote{ID: ride.QuoteID, PassengerID: passenger, Pickup: ride.Pickup, Dropoff: ride.Dropoff, Route: domain.RouteInfo{DistanceMeters: 1000, DurationSeconds: 100}, Currency: "LKR", CreatedAt: now, ExpiresAt: now.Add(time.Hour), Fares: []domain.QuoteFare{{VehicleType: "MINI", PricingRuleID: pricingID, PricingVersion: 999}}}
		if err := NewQuoteRepository(pool).Create(ctx, quote); err != nil {
			t.Fatal(err)
		}
		payload, err := json.Marshal(domain.DispatchPayload{RideID: ride.ID, VehicleType: ride.VehicleType, Pickup: ride.Pickup, Dropoff: ride.Dropoff})
		if err != nil {
			t.Fatal(err)
		}
		return ride, domain.OutboxEvent{ID: uuid.NewString(), RideID: ride.ID, EventType: domain.RideDispatchRequested, Payload: payload, Status: domain.OutboxPending, CreatedAt: now, NextAttemptAt: now}
	}
	counts := func(rideID string, want int) {
		t.Helper()
		for _, table := range []string{"rides", "ride_status_history", "ride_outbox_events"} {
			column := "ride_id"
			if table == "rides" {
				column = "id"
			}
			var count int
			if err := pool.QueryRow(ctx, "SELECT count(*) FROM "+table+" WHERE "+column+" = $1", rideID).Scan(&count); err != nil {
				t.Fatal(err)
			}
			if count != want {
				t.Fatalf("%s count = %d, want %d", table, count, want)
			}
		}
	}
	repo := NewRideRepository(pool)
	ride, event := fixture(uuid.NewString())
	if err := repo.CreateWithDispatch(ctx, ride, event); err != nil {
		t.Fatal(err)
	}
	counts(ride.ID, 1)
	// A new pool represents a restarted process reading only committed database data.
	fresh, err := pgxpool.NewWithConfig(ctx, config.Copy())
	if err != nil {
		t.Fatal(err)
	}
	var status string
	var storedPayload []byte
	err = fresh.QueryRow(ctx, `SELECT status, payload FROM ride_outbox_events WHERE id=$1`, event.ID).Scan(&status, &storedPayload)
	fresh.Close()
	if err != nil || status != "PENDING" {
		t.Fatalf("durable event: %s, %v", status, err)
	}
	var decoded domain.DispatchPayload
	if err := json.Unmarshal(storedPayload, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.RideID != ride.ID || decoded.VehicleType != ride.VehicleType || decoded.Pickup != ride.Pickup || decoded.Dropoff != ride.Dropoff {
		t.Fatalf("incorrect persisted dispatch payload: %+v", decoded)
	}
	if err := repo.CreateWithDispatch(ctx, ride, event); !errors.Is(err, domain.ErrQuoteUsed) {
		t.Fatalf("duplicate booking: %v", err)
	}
	counts(ride.ID, 1)

	// Force a database error specifically on the third insert, after ride/history.
	if _, err := pool.Exec(ctx, `ALTER TABLE ride_outbox_events ADD CONSTRAINT test_reject_insert CHECK (false) NOT VALID`); err != nil {
		t.Fatal(err)
	}
	failedRide, failedEvent := fixture(uuid.NewString())
	if err := repo.CreateWithDispatch(ctx, failedRide, failedEvent); err == nil {
		t.Fatal("expected outbox failure")
	}
	counts(failedRide.ID, 0)
	if _, err := pool.Exec(ctx, `ALTER TABLE ride_outbox_events DROP CONSTRAINT test_reject_insert`); err != nil {
		t.Fatal(err)
	}

	passenger := uuid.NewString()
	first, firstEvent := fixture(passenger)
	second, secondEvent := fixture(passenger)
	results := make(chan error, 2)
	var wg sync.WaitGroup
	for _, pair := range []struct {
		ride  domain.Ride
		event domain.OutboxEvent
	}{{first, firstEvent}, {second, secondEvent}} {
		wg.Add(1)
		go func(r domain.Ride, e domain.OutboxEvent) {
			defer wg.Done()
			results <- repo.CreateWithDispatch(ctx, r, e)
		}(pair.ride, pair.event)
	}
	wg.Wait()
	close(results)
	successes, conflicts := 0, 0
	for err := range results {
		if err == nil {
			successes++
		} else if errors.Is(err, domain.ErrActiveRideExists) {
			conflicts++
		} else {
			t.Fatal(err)
		}
	}
	if successes != 1 || conflicts != 1 {
		t.Fatalf("successes=%d conflicts=%d", successes, conflicts)
	}
	for _, id := range []string{first.ID, second.ID} {
		var count int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM rides WHERE id=$1`, id).Scan(&count); err != nil {
			t.Fatal(err)
		}
		counts(id, count)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO ride_outbox_events (id, ride_id, event_type, payload) VALUES ($1, $2, $3, '{}')`, uuid.NewString(), ride.ID, domain.RideDispatchRequested); err == nil {
		t.Fatal("duplicate dispatch event accepted")
	}
	counts(ride.ID, 1)
	upgrade, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "migrations", "000003_dispatch_recovery.up.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, string(upgrade)); err != nil {
		t.Fatal(err)
	}
	t.Run("dispatch recovery", func(t *testing.T) { testDispatchRecovery(t, pool, fixture) })
	t.Run("ride status events", func(t *testing.T) { testRideStatusEvents(t, pool, fixture) })
	downgrade, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "migrations", "000003_dispatch_recovery.down.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, string(downgrade)); err != nil {
		t.Fatal(err)
	}
	down, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "migrations", "000002_outbox.down.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, string(down)); err != nil {
		t.Fatal(err)
	}
}
