package postgres

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"fmt"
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
	"github.com/jackc/pgx/v5/pgxpool"
	httpadapter "hopon-ride-service/internal/adapters/inbound/http"
	"hopon-ride-service/internal/adapters/inbound/http/dto"
	"hopon-ride-service/internal/adapters/inbound/http/handlers"
	"hopon-ride-service/internal/adapters/inbound/http/middleware"
	"hopon-ride-service/internal/adapters/outbound/identity"
	redisadapter "hopon-ride-service/internal/adapters/outbound/redis"
	"hopon-ride-service/internal/application/usecase"
	"hopon-ride-service/internal/domain"
)

func testTripLifecycleHTTP(t *testing.T, pool *pgxpool.Pool, fixture func(string) (domain.Ride, domain.OutboxEvent)) {
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `UPDATE ride_status_outbox SET delivery_status='DELIVERED'`); err != nil {
		t.Fatal(err)
	}
	rides := NewRideRepository(pool)
	ride, event := fixture(uuid.NewString())
	if err := rides.CreateWithDispatch(ctx, ride, event); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE rides SET estimated_fare_cents=125000 WHERE id=$1`, ride.ID); err != nil {
		t.Fatal(err)
	}
	driverProfile, driverSubject, otherProfile, otherSubject := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	if _, err := rides.AssignDriver(ctx, ride.ID, driverProfile, uuid.NewString()); err != nil {
		t.Fatal(err)
	}
	redisServer := miniredis.RunT(t)
	client, err := redisadapter.NewClient(ctx, "redis://"+redisServer.Addr())
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	bus := redisadapter.NewRideEventBus(client)
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	jwks := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"keys": []any{map[string]any{"kty": "RSA", "kid": "trip-test", "alg": "RS256", "use": "sig", "n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()), "e": "AQAB"}}})
	}))
	defer jwks.Close()
	auth, err := middleware.NewAuth(jwks.URL, "test-issuer", "hopon-ride-api")
	if err != nil {
		t.Fatal(err)
	}
	token := func(sub, role string) string {
		claims := jwt.MapClaims{"iss": "test-issuer", "aud": "hopon-ride-api", "sub": sub, "exp": time.Now().Add(time.Minute).Unix(), "realm_access": map[string]any{"roles": []string{role}}}
		value := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
		value.Header["kid"] = "trip-test"
		raw, err := value.SignedString(key)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	driverToken, otherToken, passengerToken := token(driverSubject, "DRIVER"), token(otherSubject, "DRIVER"), token(ride.PassengerID, "PASSENGER")
	identityServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/drivers/me" {
			http.NotFound(w, r)
			return
		}
		profile, user := driverProfile, driverSubject
		switch r.Header.Get("Authorization") {
		case "Bearer " + driverToken:
		case "Bearer " + otherToken:
			profile, user = otherProfile, otherSubject
		default:
			w.WriteHeader(403)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"driver": map[string]string{"id": profile, "user_id": user}, "user": map[string]string{"id": user}})
	}))
	defer identityServer.Close()
	service := &usecase.Service{Rides: rides}
	server := httptest.NewServer(httpadapter.NewRouter(httpadapter.Handlers{
		Rides: &handlers.RideHandler{Service: service, RideEvents: bus}, Drivers: &handlers.DriverHandler{Service: service, Identity: identity.NewDriverIdentityClient(identityServer.URL)},
		Quotes: &handlers.QuoteHandler{Service: service}, Admin: &handlers.AdminHandler{Service: service}, Internal: &handlers.InternalHandler{Service: service},
	}, auth))
	defer server.Close()
	request := func(method, path, raw string) (*http.Response, error) {
		req, err := http.NewRequest(method, server.URL+path, nil)
		if err != nil {
			return nil, err
		}
		if raw != "" {
			req.Header.Set("Authorization", "Bearer "+raw)
		}
		return http.DefaultClient.Do(req)
	}
	check := func(method, path, raw string, want int) {
		t.Helper()
		resp, err := request(method, path, raw)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != want {
			t.Fatalf("%s %s: %d want %d", method, path, resp.StatusCode, want)
		}
	}
	activePath := "/api/v1/driver/rides/active"
	getPath := "/api/v1/driver/rides/" + ride.ID
	actionPath := "/api/v1/rides/" + ride.ID
	check("GET", activePath, "", 401)
	check("GET", activePath, passengerToken, 403)
	check("GET", getPath, otherToken, 404)
	check("POST", actionPath+"/arrive", otherToken, 403)
	check("POST", actionPath+"/start", driverToken, 409)
	check("POST", actionPath+"/complete", driverToken, 409)
	check("GET", "/api/v1/driver/rides/not-a-uuid", driverToken, 400)
	resp, err := request("GET", activePath, driverToken)
	if err != nil {
		t.Fatal(err)
	}
	var active struct {
		Ride *dto.RideResponse `json:"ride"`
	}
	err = json.NewDecoder(resp.Body).Decode(&active)
	resp.Body.Close()
	if err != nil || resp.StatusCode != 200 || active.Ride == nil || active.Ride.ID != ride.ID || active.Ride.DriverID == nil || *active.Ride.DriverID != driverProfile {
		t.Fatal("trusted profile ID did not resolve active ride", err)
	}
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/api/v1/rides/"+ride.ID+"/ws", http.Header{"Authorization": []string{"Bearer " + passengerToken}})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	read := func(status domain.RideStatus, version int) {
		t.Helper()
		conn.SetReadDeadline(time.Now().Add(4 * time.Second))
		var msg struct {
			Ride dto.RideResponse `json:"ride"`
		}
		if err := conn.ReadJSON(&msg); err != nil {
			t.Fatal(err)
		}
		if msg.Ride.Status != status || msg.Ride.Version != version {
			t.Fatalf("passenger state: %+v", msg.Ride)
		}
	}
	read(domain.RideDriverAssigned, 2)
	worker := usecase.NewRideEventWorker(NewRideEventRepository(pool), bus, slog.New(slog.NewTextHandler(io.Discard, nil)), usecase.DefaultRideEventWorkerConfig())
	for index, action := range []string{"arrive", "start", "complete"} {
		var wg sync.WaitGroup
		failures := make(chan error, 10)
		for i := 0; i < 10; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				resp, err := request("POST", actionPath+"/"+action, driverToken)
				if err != nil {
					failures <- err
					return
				}
				resp.Body.Close()
				if resp.StatusCode != 200 {
					failures <- fmt.Errorf("%s HTTP %d", action, resp.StatusCode)
				}
			}()
		}
		wg.Wait()
		close(failures)
		for err := range failures {
			t.Fatal(err)
		}
		if err := worker.ProcessOnce(ctx); err != nil {
			t.Fatal(err)
		}
		read([]domain.RideStatus{domain.RideDriverArrived, domain.RideInProgress, domain.RideCompleted}[index], index+3)
	}
	current, err := rides.GetByID(ctx, ride.ID)
	if err != nil {
		t.Fatal(err)
	}
	if current.Version != 5 || current.FinalFare == nil || current.FinalFare.Cents != 125000 || current.ArrivedAt == nil || current.StartedAt == nil || current.CompletedAt == nil {
		t.Fatalf("trip persistence: %+v", current)
	}
	for _, table := range []string{"ride_status_history", "ride_status_outbox"} {
		var count int
		if err := pool.QueryRow(ctx, "SELECT count(*) FROM "+table+" WHERE ride_id=$1", ride.ID).Scan(&count); err != nil || count != 5 {
			t.Fatal("duplicate lifecycle history/events", table, count, err)
		}
	}
	resp, err = request("GET", activePath, driverToken)
	if err != nil {
		t.Fatal(err)
	}
	active.Ride = nil
	err = json.NewDecoder(resp.Body).Decode(&active)
	resp.Body.Close()
	if err != nil || active.Ride != nil {
		t.Fatal("completed ride still active", err)
	}
	check("GET", getPath, driverToken, 200)
	resp, err = request("GET", "/api/v1/driver/rides/history", driverToken)
	if err != nil {
		t.Fatal(err)
	}
	var history []dto.RideResponse
	err = json.NewDecoder(resp.Body).Decode(&history)
	resp.Body.Close()
	if err != nil || len(history) != 1 || history[0].Status != domain.RideCompleted {
		t.Fatal("completed trip missing from history", err)
	}
}
