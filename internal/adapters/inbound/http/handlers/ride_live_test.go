package handlers

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"hopon-ride-service/internal/adapters/inbound/http/middleware"
	redisadapter "hopon-ride-service/internal/adapters/outbound/redis"
	"hopon-ride-service/internal/application/ports"
	"hopon-ride-service/internal/application/usecase"
	"hopon-ride-service/internal/domain"
)

type liveRepository struct {
	ports.RideRepository
	mu    sync.Mutex
	ride  domain.Ride
	reads int
}

type snapshotRaceSubscriber struct {
	ports.RideEventSubscriber
	afterSubscribe func()
}

func (s snapshotRaceSubscriber) SubscribeRideEvents(ctx context.Context, id string) (ports.RideEventSubscription, error) {
	sub, err := s.RideEventSubscriber.SubscribeRideEvents(ctx, id)
	if err == nil {
		s.afterSubscribe()
	}
	return sub, err
}

func (r *liveRepository) GetByID(context.Context, string) (domain.Ride, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reads++
	return r.ride, nil
}

func TestRideLive(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	jwks := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []any{map[string]any{
			"kty": "RSA", "kid": "test", "alg": "RS256", "use": "sig",
			"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()), "e": "AQAB",
		}}})
	}))
	defer jwks.Close()
	auth, err := middleware.NewAuth(jwks.URL, "test-issuer", "hopon-ride-api")
	if err != nil {
		t.Fatal(err)
	}
	redisServer := miniredis.RunT(t)
	client, err := redisadapter.NewClient(context.Background(), "redis://"+redisServer.Addr())
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	otherClient, err := redisadapter.NewClient(context.Background(), "redis://"+redisServer.Addr())
	if err != nil {
		t.Fatal(err)
	}
	defer otherClient.Close()
	bus := redisadapter.NewRideEventBus(client)
	otherBus := redisadapter.NewRideEventBus(otherClient)
	rideID := uuid.NewString()
	repo := &liveRepository{ride: domain.Ride{ID: rideID, PassengerID: "owner", Status: domain.RideSearching, Version: 1}}
	h := &RideHandler{Service: &usecase.Service{Rides: repo}, RideEvents: bus}
	mux := http.NewServeMux()
	mux.Handle("GET /rides/live/{rideId}", auth.RequireAuth(middleware.RequireRole("PASSENGER")(http.HandlerFunc(h.Live))))
	server := httptest.NewServer(middleware.Logging(slog.New(slog.NewTextHandler(io.Discard, nil)))(mux))
	defer server.Close()
	tokenWithExpiry := func(sub string, expires time.Time) string {
		role := "PASSENGER"
		if sub == "driver-role" {
			role = "DRIVER"
		}
		value := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
			"iss": "test-issuer", "aud": "hopon-ride-api", "sub": sub,
			"exp": expires.Unix(), "realm_access": map[string]any{"roles": []string{role}},
		})
		value.Header["kid"] = "test"
		signed, err := value.SignedString(key)
		if err != nil {
			t.Fatal(err)
		}
		return signed
	}
	token := func(sub string) string { return tokenWithExpiry(sub, time.Now().Add(time.Minute)) }
	endpoint := "ws" + strings.TrimPrefix(server.URL, "http") + "/rides/live/" + rideID
	for _, test := range []struct {
		name, token string
		status      int
	}{
		{"missing token", "", 401}, {"invalid token", "bad", 401}, {"other passenger", token("other"), 404}, {"wrong role", token("driver-role"), 403},
	} {
		t.Run(test.name, func(t *testing.T) {
			conn, response, err := websocket.DefaultDialer.Dial(endpoint, http.Header{"Authorization": []string{"Bearer " + test.token}})
			if conn != nil {
				conn.Close()
			}
			if err == nil || response == nil {
				t.Fatal("expected handshake rejection")
			}
			defer response.Body.Close()
			if response.StatusCode != test.status {
				t.Fatalf("status = %d, want %d", response.StatusCode, test.status)
			}
		})
	}
	t.Run("origin rejected", func(t *testing.T) {
		conn, response, err := websocket.DefaultDialer.Dial(endpoint, http.Header{"Authorization": []string{"Bearer " + token("owner")}, "Origin": []string{"https://evil.example"}})
		if conn != nil {
			conn.Close()
		}
		if err == nil || response == nil {
			t.Fatal("origin accepted")
		}
		response.Body.Close()
		if response.StatusCode != 403 {
			t.Fatal(response.StatusCode)
		}
	})
	conn, _, err := websocket.DefaultDialer.Dial(endpoint, http.Header{"Authorization": []string{"Bearer " + token("owner")}})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	read := func(want string, version int) {
		t.Helper()
		_ = conn.SetReadDeadline(time.Now().Add(4 * time.Second))
		var message struct {
			Type string `json:"type"`
			Ride struct {
				Version int `json:"version"`
			} `json:"ride"`
		}
		if err := conn.ReadJSON(&message); err != nil {
			t.Fatal(err)
		}
		if message.Type != want || message.Ride.Version != version {
			t.Fatalf("unexpected message: %+v", message)
		}
	}
	read("RIDE_SNAPSHOT", 1)
	// A second API instance subscribes through a separate Redis client.
	otherHandler := &RideHandler{Service: h.Service, RideEvents: otherBus}
	otherMux := http.NewServeMux()
	otherMux.Handle("GET /rides/{rideId}/ws", auth.RequireAuth(middleware.RequireRole("PASSENGER")(http.HandlerFunc(otherHandler.WebSocket))))
	otherServer := httptest.NewServer(otherMux)
	defer otherServer.Close()
	otherConn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(otherServer.URL, "http")+"/rides/"+rideID+"/ws", http.Header{"Authorization": []string{"Bearer " + token("owner")}})
	if err != nil {
		t.Fatal(err)
	}
	defer otherConn.Close()
	readModern := func(want string, version int) {
		t.Helper()
		otherConn.SetReadDeadline(time.Now().Add(4 * time.Second))
		var msg struct {
			Type    string `json:"type"`
			RideID  string `json:"ride_id"`
			Version int    `json:"version"`
		}
		if err := otherConn.ReadJSON(&msg); err != nil {
			t.Fatal(err)
		}
		if msg.Type != want || msg.Version != version || msg.RideID != rideID {
			t.Fatalf("modern snapshot: %+v", msg)
		}
	}
	readModern("ride.snapshot", 1)
	// No database reads happen merely because a second has elapsed.
	repo.mu.Lock()
	before := repo.reads
	repo.mu.Unlock()
	time.Sleep(1100 * time.Millisecond)
	repo.mu.Lock()
	after := repo.reads
	repo.mu.Unlock()
	if after != before {
		t.Fatal("one-second database polling still active")
	}
	// Duplicate and old notifications cause no reads; a newer hint loads PG state.
	if err := bus.PublishRideEvent(context.Background(), domain.RideStatusMessage{Type: "ride.status.changed", RideID: rideID, Version: 1}); err != nil {
		t.Fatal(err)
	}
	repo.mu.Lock()
	repo.ride.Status, repo.ride.Version = domain.RideDriverAssigned, 2
	repo.mu.Unlock()
	if err := otherBus.PublishRideEvent(context.Background(), domain.RideStatusMessage{Type: "ride.status.changed", RideID: rideID, Version: 2, Status: domain.RideDriverAssigned}); err != nil {
		t.Fatal(err)
	}
	read("DRIVER_ASSIGNED", 2)
	readModern("ride.status", 2)
	repo.mu.Lock()
	repo.ride.Status, repo.ride.Version = domain.RideCancelled, 3
	repo.mu.Unlock()
	if err := otherBus.PublishRideEvent(context.Background(), domain.RideStatusMessage{Type: "ride.status.changed", RideID: rideID, Version: 3, Status: domain.RideCancelled}); err != nil {
		t.Fatal(err)
	}
	read("CANCELLED", 3)
	readModern("ride.status", 3)
	_, _, err = conn.ReadMessage()
	if !websocket.IsCloseError(err, websocket.CloseNormalClosure) {
		t.Fatalf("expected normal close, got %v", err)
	}
	// A callback may finish matching before the app connects or reconnects.
	repo.mu.Lock()
	repo.ride.Status, repo.ride.Version = domain.RideNoDriverFound, 4
	repo.mu.Unlock()
	reconnected, _, err := websocket.DefaultDialer.Dial(endpoint, http.Header{"Authorization": []string{"Bearer " + token("owner")}})
	if err != nil {
		t.Fatal(err)
	}
	defer reconnected.Close()
	_ = reconnected.SetReadDeadline(time.Now().Add(4 * time.Second))
	var snapshot struct {
		Type string `json:"type"`
		Ride struct {
			Status string `json:"status"`
		} `json:"ride"`
	}
	if err := reconnected.ReadJSON(&snapshot); err != nil {
		t.Fatal(err)
	}
	if snapshot.Type != "RIDE_SNAPSHOT" || snapshot.Ride.Status != "NO_DRIVER_FOUND" {
		t.Fatalf("unexpected reconnect snapshot: %+v", snapshot)
	}
	t.Run("token expires while connected", func(t *testing.T) {
		repo.mu.Lock()
		repo.ride.Status = domain.RideSearching
		repo.ride.Version = 5
		repo.mu.Unlock()
		connection, _, err := websocket.DefaultDialer.Dial(endpoint, http.Header{"Authorization": []string{"Bearer " + tokenWithExpiry("owner", time.Now().Add(2*time.Second))}})
		if err != nil {
			t.Fatal(err)
		}
		defer connection.Close()
		connection.SetReadDeadline(time.Now().Add(4 * time.Second))
		if _, _, err := connection.ReadMessage(); err != nil {
			t.Fatal(err)
		}
		if _, _, err := connection.ReadMessage(); !websocket.IsCloseError(err, 4001) {
			t.Fatalf("expected token-expiry close: %v", err)
		}
	})
	t.Run("subscription race and safety sync", func(t *testing.T) {
		update := func(status domain.RideStatus, version int) {
			repo.mu.Lock()
			repo.ride.Status = status
			repo.ride.Version = version
			repo.mu.Unlock()
		}
		update(domain.RideSearching, 6)
		// Change state immediately after Redis confirms the subscription, before
		// the initial snapshot is read. No notification is needed to recover it.
		raceBus := snapshotRaceSubscriber{RideEventSubscriber: bus, afterSubscribe: func() { update(domain.RideDriverAssigned, 7) }}
		handler := &RideHandler{Service: h.Service, RideEvents: raceBus, LiveSyncInterval: 50 * time.Millisecond, AllowedOrigins: map[string]bool{"https://passenger.example": true}}
		mux := http.NewServeMux()
		mux.Handle("GET /rides/{rideId}/ws", auth.RequireAuth(middleware.RequireRole("PASSENGER")(http.HandlerFunc(handler.WebSocket))))
		server := httptest.NewServer(mux)
		defer server.Close()
		connection, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/rides/"+rideID+"/ws", http.Header{"Authorization": []string{"Bearer " + token("owner")}, "Origin": []string{"https://passenger.example"}})
		if err != nil {
			t.Fatal(err)
		}
		defer connection.Close()
		read := func(want string, version int) {
			t.Helper()
			connection.SetReadDeadline(time.Now().Add(2 * time.Second))
			var msg struct {
				Type    string `json:"type"`
				Version int    `json:"version"`
			}
			if err := connection.ReadJSON(&msg); err != nil {
				t.Fatal(err)
			}
			if msg.Type != want || msg.Version != version {
				t.Fatalf("unexpected snapshot: %+v", msg)
			}
		}
		read("ride.snapshot", 7)
		update(domain.RideDriverArrived, 8)
		read("ride.status", 8)
	})
}
