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

	"github.com/golang-jwt/jwt/v5"
	"github.com/gorilla/websocket"
	"hopon-ride-service/internal/adapters/inbound/http/middleware"
	"hopon-ride-service/internal/application/ports"
	"hopon-ride-service/internal/application/usecase"
	"hopon-ride-service/internal/domain"
)

type liveRepository struct {
	ports.RideRepository
	mu   sync.Mutex
	ride domain.Ride
}

func (r *liveRepository) GetByID(context.Context, string) (domain.Ride, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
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
	repo := &liveRepository{ride: domain.Ride{ID: "ride-1", PassengerID: "owner", Status: domain.RideSearching, Version: 1}}
	h := &RideHandler{Service: &usecase.Service{Rides: repo}}
	mux := http.NewServeMux()
	mux.Handle("GET /rides/live/{rideId}", auth.RequireAuth(middleware.RequireRole("PASSENGER")(http.HandlerFunc(h.Live))))
	server := httptest.NewServer(middleware.Logging(slog.New(slog.NewTextHandler(io.Discard, nil)))(mux))
	defer server.Close()
	token := func(sub string) string {
		value := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
			"iss": "test-issuer", "aud": "hopon-ride-api", "sub": sub,
			"exp": time.Now().Add(time.Minute).Unix(), "realm_access": map[string]any{"roles": []string{"PASSENGER"}},
		})
		value.Header["kid"] = "test"
		signed, err := value.SignedString(key)
		if err != nil {
			t.Fatal(err)
		}
		return signed
	}
	endpoint := "ws" + strings.TrimPrefix(server.URL, "http") + "/rides/live/ride-1"
	for _, test := range []struct {
		name, token string
		status      int
	}{
		{"missing token", "", 401}, {"invalid token", "bad", 401}, {"other passenger", token("other"), 404},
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
	repo.mu.Lock()
	repo.ride.Status, repo.ride.Version = domain.RideDriverAssigned, 2
	repo.mu.Unlock()
	read("DRIVER_ASSIGNED", 2)
	repo.mu.Lock()
	repo.ride.Status, repo.ride.Version = domain.RideCancelled, 3
	repo.mu.Unlock()
	read("CANCELLED", 3)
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
}
