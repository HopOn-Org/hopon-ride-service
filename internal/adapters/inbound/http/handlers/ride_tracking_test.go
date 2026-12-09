package handlers

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"github.com/alicebob/miniredis/v2"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"hopon-ride-service/internal/adapters/inbound/http/middleware"
	redisadapter "hopon-ride-service/internal/adapters/outbound/redis"
	"hopon-ride-service/internal/application/usecase"
	"hopon-ride-service/internal/domain"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type testTrackingETA struct {
	mu           sync.Mutex
	destinations []domain.GeoPoint
	block        bool
}

func (e *testTrackingETA) CalculateETA(ctx context.Context, _, dest domain.GeoPoint) (domain.TrackingETA, error) {
	e.mu.Lock()
	e.destinations = append(e.destinations, dest)
	blocked := e.block
	e.mu.Unlock()
	if blocked {
		<-ctx.Done()
		return domain.TrackingETA{}, ctx.Err()
	}
	return domain.TrackingETA{DurationSeconds: 120, DistanceMeters: 1000, CalculatedAt: time.Now()}, nil
}
func TestAssignedDriverTrackingWebSocket(t *testing.T) {
	for _, blocked := range []bool{false, true} {
		t.Run(fmt.Sprint("blocked ETA=", blocked), func(t *testing.T) {
			ctx := context.Background()
			serverRedis := miniredis.RunT(t)
			client, err := redisadapter.NewClient(ctx, "redis://"+serverRedis.Addr())
			if err != nil {
				t.Fatal(err)
			}
			defer client.Close()
			driver, vehicle, rideID := uuid.NewString(), uuid.NewString(), uuid.NewString()
			repo := &liveRepository{ride: domain.Ride{ID: rideID, PassengerID: "owner", DriverID: &driver, VehicleID: &vehicle, Status: domain.RideDriverAssigned, Version: 2, Pickup: domain.GeoPoint{Latitude: 6.9, Longitude: 79.8}, Dropoff: domain.GeoPoint{Latitude: 6.8, Longitude: 79.9}}}
			gps := func(lat float64, recorded time.Time, publish bool) {
				t.Helper()
				now := time.Now()
				if err := client.HSet(ctx, "driver:"+driver+":state", "vehicle_id", vehicle, "lat", lat, "lng", 79.8, "recorded_at", recorded.UnixMilli(), "updated_at", now.UnixMilli()).Err(); err != nil {
					t.Fatal(err)
				}
				if publish {
					body := fmt.Sprintf(`{"driver_id":%q,"vehicle_id":%q,"latitude":%v,"longitude":79.8,"recorded_at_ms":%d,"updated_at_ms":%d}`, driver, vehicle, lat, recorded.UnixMilli(), now.UnixMilli())
					if err := client.Publish(ctx, redisadapter.DriverLocationChannel(driver), body).Err(); err != nil {
						t.Fatal(err)
					}
				}
			}
			now := time.Now()
			gps(6.9, now, false)
			eta := &testTrackingETA{block: blocked}
			bus := redisadapter.NewRideEventBus(client)
			handler := &RideTrackingHandler{Tracking: usecase.NewRideTrackingService(repo, redisadapter.NewDriverTrackingSource(client), eta, 30*time.Second), Events: bus, ETAInterval: time.Hour, RoutesTimeout: time.Second, SyncInterval: 100 * time.Millisecond}
			key, err := rsa.GenerateKey(rand.Reader, 2048)
			if err != nil {
				t.Fatal(err)
			}
			jwks := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				json.NewEncoder(w).Encode(map[string]any{"keys": []any{map[string]any{"kty": "RSA", "kid": "tracking", "alg": "RS256", "use": "sig", "n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()), "e": "AQAB"}}})
			}))
			defer jwks.Close()
			auth, err := middleware.NewAuth(jwks.URL, "issuer", "ride-api")
			if err != nil {
				t.Fatal(err)
			}
			token := func(sub, role string) string {
				v := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{"iss": "issuer", "aud": "ride-api", "sub": sub, "exp": time.Now().Add(time.Minute).Unix(), "realm_access": map[string]any{"roles": []string{role}}})
				v.Header["kid"] = "tracking"
				raw, err := v.SignedString(key)
				if err != nil {
					t.Fatal(err)
				}
				return raw
			}
			mux := http.NewServeMux()
			mux.Handle("GET /rides/{rideId}/tracking/ws", auth.RequireAuth(middleware.RequireRole("PASSENGER")(handler)))
			server := httptest.NewServer(mux)
			defer server.Close()
			endpoint := "ws" + strings.TrimPrefix(server.URL, "http") + "/rides/" + rideID + "/tracking/ws?driver_id=" + uuid.NewString()
			for _, tc := range []struct {
				token string
				code  int
			}{{"", 401}, {token("other", "PASSENGER"), 404}, {token("owner", "DRIVER"), 403}} {
				c, r, err := websocket.DefaultDialer.Dial(endpoint, http.Header{"Authorization": []string{"Bearer " + tc.token}})
				if c != nil {
					c.Close()
				}
				if err == nil || r == nil || r.StatusCode != tc.code {
					t.Fatalf("unauthorized tracking accepted: %v", err)
				}
				r.Body.Close()
			}
			conn, _, err := websocket.DefaultDialer.Dial(endpoint, http.Header{"Authorization": []string{"Bearer " + token("owner", "PASSENGER")}})
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			readUntil := func(want func(domain.TrackingUpdate) bool) domain.TrackingUpdate {
				t.Helper()
				conn.SetReadDeadline(time.Now().Add(3 * time.Second))
				for {
					var update domain.TrackingUpdate
					if err := conn.ReadJSON(&update); err != nil {
						t.Fatal(err)
					}
					if update.DriverID != driver {
						t.Fatal("arbitrary driver subscribed")
					}
					if want(update) {
						return update
					}
				}
			}
			readUntil(func(u domain.TrackingUpdate) bool { return u.Location != nil && u.Location.Latitude == 6.9 })
			if !blocked {
				readUntil(func(u domain.TrackingUpdate) bool { return u.ETA != nil })
			}
			gps(6.91, now.Add(time.Millisecond), true)
			readUntil(func(u domain.TrackingUpdate) bool { return u.Location != nil && u.Location.Latitude == 6.91 })
			if !blocked {
				eta.mu.Lock()
				calls := len(eta.destinations)
				eta.mu.Unlock()
				if calls != 1 {
					t.Fatal("ETA recomputed per GPS")
				}
				repo.mu.Lock()
				repo.ride.Status = domain.RideInProgress
				repo.ride.Version = 4
				repo.mu.Unlock()
				if err := bus.PublishRideEvent(ctx, domain.RideStatusMessage{Type: "ride.status.changed", RideID: rideID, Version: 4, Status: domain.RideInProgress}); err != nil {
					t.Fatal(err)
				}
				readUntil(func(u domain.TrackingUpdate) bool { return u.Target == domain.TrackingDestination && u.ETA != nil })
				eta.mu.Lock()
				last := eta.destinations[len(eta.destinations)-1]
				eta.mu.Unlock()
				if last.Latitude != 6.8 {
					t.Fatal("ETA target did not switch")
				}
			}
			// No status publication: checking PG before a GPS emission must still revoke access.
			repo.mu.Lock()
			repo.ride.Status = domain.RideCompleted
			repo.ride.Version = 5
			repo.mu.Unlock()
			gps(6.92, now.Add(2*time.Millisecond), true)
			terminal := readUntil(func(u domain.TrackingUpdate) bool { return !u.TrackingActive })
			if terminal.Location != nil || terminal.ETA != nil {
				t.Fatal("terminal ride exposed GPS")
			}
			if _, _, err := conn.ReadMessage(); !websocket.IsCloseError(err, 1000) {
				t.Fatal("terminal socket not closed", err)
			}
			// Terminal and searching rides cannot establish a new tracking stream.
			for _, status := range []domain.RideStatus{domain.RideCompleted, domain.RideSearching} {
				repo.mu.Lock()
				repo.ride.Status = status
				repo.mu.Unlock()
				c, r, err := websocket.DefaultDialer.Dial(endpoint, http.Header{"Authorization": []string{"Bearer " + token("owner", "PASSENGER")}})
				if c != nil {
					c.Close()
				}
				if err == nil || r == nil || r.StatusCode != 409 {
					t.Fatal("inactive ride tracked")
				}
				r.Body.Close()
			}
			// A recently ingested but old device timestamp is stale in the initial snapshot.
			repo.mu.Lock()
			repo.ride.Status = domain.RideDriverAssigned
			repo.ride.Version = 6
			repo.mu.Unlock()
			gps(6.9, time.Now().Add(-time.Minute), false)
			conn, _, err = websocket.DefaultDialer.Dial(endpoint, http.Header{"Authorization": []string{"Bearer " + token("owner", "PASSENGER")}})
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			stale := readUntil(func(u domain.TrackingUpdate) bool { return u.LocationStale })
			if stale.Location != nil || stale.ETA != nil {
				t.Fatal("stale GPS exposed")
			}
		})
	}
}
