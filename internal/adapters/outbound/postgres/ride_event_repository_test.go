package postgres

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/jackc/pgx/v5/pgxpool"
	"hopon-ride-service/internal/adapters/inbound/http/handlers"
	"hopon-ride-service/internal/adapters/inbound/http/middleware"
	redisadapter "hopon-ride-service/internal/adapters/outbound/redis"
	"hopon-ride-service/internal/application/usecase"
	"hopon-ride-service/internal/domain"
)

func testRideStatusEvents(t *testing.T, pool *pgxpool.Pool, fixture func(string) (domain.Ride, domain.OutboxEvent)) {
	ctx := context.Background()
	exec := func(t *testing.T, sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	migration := func(t *testing.T, direction string) {
		t.Helper()
		sql, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "migrations", "000004_ride_status_events."+direction+".sql"))
		if err != nil {
			t.Fatal(err)
		}
		exec(t, string(sql))
	}
	migration(t, "up")
	defer migration(t, "down")
	events := NewRideEventRepository(pool)
	rides := NewRideRepository(pool)
	create := func(t *testing.T) domain.Ride {
		t.Helper()
		r, e := fixture(uuid.NewString())
		if err := rides.CreateWithDispatch(ctx, r, e); err != nil {
			t.Fatal(err)
		}
		return r
	}
	count := func(t *testing.T, id string, want int) {
		t.Helper()
		var count int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM ride_status_outbox WHERE ride_id=$1`, id).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != want {
			t.Fatalf("status outbox count %d want %d", count, want)
		}
	}
	var initial int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM ride_status_outbox`).Scan(&initial); err != nil || initial != 0 {
		t.Fatal("unexpected backfill", err)
	}
	t.Run("trigger atomicity and version guard", func(t *testing.T) {
		r := create(t)
		count(t, r.ID, 1)
		var previous *string
		var status string
		var version int
		if err := pool.QueryRow(ctx, `SELECT previous_status,ride_status,ride_version FROM ride_status_outbox WHERE ride_id=$1`, r.ID).Scan(&previous, &status, &version); err != nil || previous != nil || status != "SEARCHING" || version != 1 {
			t.Fatal("invalid booking event", err)
		}
		if _, err := pool.Exec(ctx, `UPDATE rides SET status='NO_DRIVER_FOUND' WHERE id=$1`, r.ID); err == nil {
			t.Fatal("unversioned update accepted")
		}
		count(t, r.ID, 1)
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `UPDATE rides SET status='NO_DRIVER_FOUND',version=version+1 WHERE id=$1`, r.ID); err != nil {
			tx.Rollback(ctx)
			t.Fatal(err)
		}
		if err := tx.Rollback(ctx); err != nil {
			t.Fatal(err)
		}
		count(t, r.ID, 1)
		exec(t, `UPDATE rides SET status=status WHERE id=$1`, r.ID)
		count(t, r.ID, 1)
		// A failure in the notification insert rolls back the entire ride creation.
		exec(t, `ALTER TABLE ride_status_outbox ADD CONSTRAINT test_status_failure CHECK (false) NOT VALID`)
		failed, e := fixture(uuid.NewString())
		if err := rides.CreateWithDispatch(ctx, failed, e); err == nil {
			t.Fatal("expected trigger failure")
		}
		for _, table := range []string{"rides", "ride_status_history", "ride_outbox_events", "ride_status_outbox"} {
			column := "ride_id"
			if table == "rides" {
				column = "id"
			}
			var found int
			if err := pool.QueryRow(ctx, "SELECT count(*) FROM "+table+" WHERE "+column+"=$1", failed.ID).Scan(&found); err != nil || found != 0 {
				t.Fatal("partial booking after trigger failure", err)
			}
		}
		exec(t, `ALTER TABLE ride_status_outbox DROP CONSTRAINT test_status_failure`)
	})
	t.Run("all lifecycle statuses", func(t *testing.T) {
		r := create(t)
		if _, err := rides.AssignDriver(ctx, r.ID, uuid.NewString(), uuid.NewString()); err != nil {
			t.Fatal(err)
		}
		expected := domain.RideDriverAssigned
		for _, next := range []domain.RideStatus{domain.RideDriverArrived, domain.RideInProgress, domain.RideCompleted} {
			if _, err := rides.Transition(ctx, r.ID, expected, next, "test", nil, nil); err != nil {
				t.Fatal(err)
			}
			expected = next
		}
		count(t, r.ID, 5)
		rows, err := pool.Query(ctx, `SELECT ride_version,previous_status,ride_status FROM ride_status_outbox WHERE ride_id=$1 ORDER BY ride_version`, r.ID)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		previous := ""
		index := 0
		for rows.Next() {
			var version int
			var prev *string
			var status string
			if err := rows.Scan(&version, &prev, &status); err != nil {
				t.Fatal(err)
			}
			index++
			if version != index || (prev != nil && *prev != previous) {
				t.Fatal("broken status sequence")
			}
			previous = status
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		for _, next := range []domain.RideStatus{domain.RideCancelled, domain.RideNoDriverFound} {
			r := create(t)
			if _, err := rides.Transition(ctx, r.ID, domain.RideSearching, next, "test", nil, nil); err != nil {
				t.Fatal(err)
			}
			count(t, r.ID, 2)
		}
	})
	t.Run("concurrent claim lease recovery and stale owner", func(t *testing.T) {
		exec(t, `UPDATE ride_status_outbox SET delivery_status='DELIVERED'`)
		r := create(t)
		var wg sync.WaitGroup
		results := make(chan []domain.RideStatusEvent, 2)
		failures := make(chan error, 2)
		for i := 0; i < 2; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				rows, err := NewRideEventRepository(pool).ClaimPending(ctx, 1, time.Minute)
				results <- rows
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
		var claimed []domain.RideStatusEvent
		for rows := range results {
			claimed = append(claimed, rows...)
		}
		if len(claimed) != 1 || claimed[0].RideID != r.ID {
			t.Fatal("duplicate concurrent claim")
		}
		old := claimed[0]
		exec(t, `UPDATE ride_status_outbox SET locked_until=NOW()-INTERVAL '1 second' WHERE id=$1`, old.ID)
		if err := events.MarkDelivered(ctx, old.ID, old.LockToken); !errors.Is(err, domain.ErrConflict) {
			t.Fatal("expired lease acknowledged", err)
		}
		reclaimed, err := NewRideEventRepository(pool).ClaimPending(ctx, 1, time.Minute)
		if err != nil || len(reclaimed) != 1 {
			t.Fatal(err)
		}
		current := reclaimed[0]
		if current.Attempts != 2 || current.LockToken == old.LockToken {
			t.Fatal("lease not recovered")
		}
		if err := events.Retry(ctx, old.ID, old.LockToken, time.Now(), "stale"); !errors.Is(err, domain.ErrConflict) {
			t.Fatal("stale retry accepted", err)
		}
		if err := events.MarkDelivered(ctx, old.ID, old.LockToken); !errors.Is(err, domain.ErrConflict) {
			t.Fatal("stale acknowledgement accepted", err)
		}
		if err := events.MarkDelivered(ctx, current.ID, current.LockToken); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("PostgreSQL to Redis to passenger WebSocket", func(t *testing.T) {
		exec(t, `UPDATE ride_status_outbox SET delivery_status='DELIVERED'`)
		redisServer := miniredis.RunT(t)
		client, err := redisadapter.NewClient(ctx, "redis://"+redisServer.Addr())
		if err != nil {
			t.Fatal(err)
		}
		defer client.Close()
		bus := redisadapter.NewRideEventBus(client)
		service := &usecase.Service{Rides: rides}
		cfg := usecase.DefaultRideEventWorkerConfig()
		worker := usecase.NewRideEventWorker(events, bus, slog.New(slog.NewTextHandler(io.Discard, nil)), cfg)
		r := create(t)
		key, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			t.Fatal(err)
		}
		jwks := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			json.NewEncoder(w).Encode(map[string]any{"keys": []any{map[string]any{"kty": "RSA", "kid": "test", "alg": "RS256", "use": "sig", "n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()), "e": "AQAB"}}})
		}))
		defer jwks.Close()
		auth, err := middleware.NewAuth(jwks.URL, "test-issuer", "hopon-ride-api")
		if err != nil {
			t.Fatal(err)
		}
		token := func(sub, role string) string {
			value := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{"iss": "test-issuer", "aud": "hopon-ride-api", "sub": sub, "exp": time.Now().Add(time.Minute).Unix(), "realm_access": map[string]any{"roles": []string{role}}})
			value.Header["kid"] = "test"
			signed, err := value.SignedString(key)
			if err != nil {
				t.Fatal(err)
			}
			return signed
		}
		h := &handlers.RideHandler{Service: service, RideEvents: bus}
		internal := &handlers.InternalHandler{Service: service}
		mux := http.NewServeMux()
		mux.Handle("GET /rides/{rideId}/ws", auth.RequireAuth(middleware.RequireRole("PASSENGER")(http.HandlerFunc(h.WebSocket))))
		mux.Handle("POST /internal/{rideId}/assign", auth.RequireAuth(middleware.RequireRole("MATCHING_SERVICE")(http.HandlerFunc(internal.Assign))))
		server := httptest.NewServer(mux)
		defer server.Close()
		endpoint := "ws" + strings.TrimPrefix(server.URL, "http") + "/rides/" + r.ID + "/ws"
		conn, _, err := websocket.DefaultDialer.Dial(endpoint, http.Header{"Authorization": []string{"Bearer " + token(r.PassengerID, "PASSENGER")}})
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		read := func(want domain.RideStatus, version int) {
			t.Helper()
			conn.SetReadDeadline(time.Now().Add(4 * time.Second))
			var message struct {
				Status  domain.RideStatus `json:"status"`
				Version int               `json:"version"`
			}
			if err := conn.ReadJSON(&message); err != nil {
				t.Fatal(err)
			}
			if message.Status != want || message.Version != version {
				t.Fatalf("WebSocket state: %+v", message)
			}
		}
		read(domain.RideSearching, 1)
		// Publishing failure keeps the trigger event pending for a future worker run.
		redisServer.SetError("ERR publish unavailable")
		if err := worker.ProcessOnce(ctx); err != nil {
			t.Fatal(err)
		}
		var delivery string
		if err := pool.QueryRow(ctx, `SELECT delivery_status FROM ride_status_outbox WHERE ride_id=$1`, r.ID).Scan(&delivery); err != nil || delivery != "PENDING" {
			t.Fatal("failed publish lost event", err)
		}
		redisServer.SetError("")
		exec(t, `UPDATE ride_status_outbox SET next_attempt_at=NOW() WHERE ride_id=$1`, r.ID)
		if err := worker.ProcessOnce(ctx); err != nil {
			t.Fatal(err)
		}
		// Exercise the authenticated Matching callback, then publish its trigger event.
		body := `{"driver_id":"` + uuid.NewString() + `","vehicle_id":"` + uuid.NewString() + `"}`
		request, err := http.NewRequest(http.MethodPost, server.URL+"/internal/"+r.ID+"/assign", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Authorization", "Bearer "+token(uuid.NewString(), "MATCHING_SERVICE"))
		request.Header.Set("Content-Type", "application/json")
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != 200 {
			t.Fatalf("assignment callback: %d", response.StatusCode)
		}
		if err := worker.ProcessOnce(ctx); err != nil {
			t.Fatal(err)
		}
		read(domain.RideDriverAssigned, 2)
		// No notification during disconnect: reconnect must still load the terminal PG state.
		conn.Close()
		if _, err := rides.Transition(ctx, r.ID, domain.RideDriverAssigned, domain.RideCancelled, r.PassengerID, nil, nil); err != nil {
			t.Fatal(err)
		}
		conn, _, err = websocket.DefaultDialer.Dial(endpoint, http.Header{"Authorization": []string{"Bearer " + token(r.PassengerID, "PASSENGER")}})
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		read(domain.RideCancelled, 3)
	})
	t.Run("driver trip lifecycle HTTP", func(t *testing.T) { testTripLifecycleHTTP(t, pool, fixture) })
}
