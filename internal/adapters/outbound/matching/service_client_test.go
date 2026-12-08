package matching

import (
	"context"
	"encoding/json"
	"fmt"
	"hopon-ride-service/internal/application/ports"
	"hopon-ride-service/internal/domain"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestServiceClientCachesAndRefreshesTokens(t *testing.T) {
	var tokens, calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			id, secret, ok := r.BasicAuth()
			if !ok || id != "ride" || secret != "secret" || r.FormValue("grant_type") != "client_credentials" {
				t.Error("bad credentials")
			}
			n := tokens.Add(1)
			json.NewEncoder(w).Encode(map[string]any{"access_token": fmt.Sprintf("token-%d", n), "token_type": "Bearer", "expires_in": 300})
			return
		}
		n := calls.Add(1)
		if n == 1 {
			w.WriteHeader(401)
			return
		}
		if r.Header.Get("Authorization") != "Bearer token-2" || r.Header.Get("Idempotency-Key") != "550e8400-e29b-41d4-a716-446655440000" {
			t.Error("bad service authentication")
		}
		if r.URL.Path == "/internal/v1/matches" {
			var q ports.MatchRequest
			if json.NewDecoder(r.Body).Decode(&q) != nil || q.VehicleType != "MINI" {
				t.Error("bad payload")
			}
		}
		w.WriteHeader(202)
	}))
	defer server.Close()
	c := NewServiceClient(server.URL, server.URL+"/token", "ride", "secret")
	id := "550e8400-e29b-41d4-a716-446655440000"
	if e := c.RequestMatch(context.Background(), ports.MatchRequest{RideID: id, VehicleType: "MINI", Pickup: domain.GeoPoint{Latitude: 6.9, Longitude: 79.9}}); e != nil {
		t.Fatal(e)
	}
	if e := c.CancelMatch(context.Background(), id); e != nil {
		t.Fatal(e)
	}
	if tokens.Load() != 2 || calls.Load() != 3 {
		t.Fatal("token not refreshed/cached")
	}
}
func TestServiceClientRejectsConflictAndRedirect(t *testing.T) {
	for _, status := range []int{302, 409, 503} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/token" {
					w.Write([]byte(`{"access_token":"token","token_type":"Bearer","expires_in":300}`))
					return
				}
				w.Header().Set("Location", "https://example.invalid")
				w.WriteHeader(status)
			}))
			defer server.Close()
			c := NewServiceClient(server.URL, server.URL+"/token", "ride", "secret")
			if e := c.CancelMatch(context.Background(), "550e8400-e29b-41d4-a716-446655440000"); e == nil {
				t.Fatal("failed callback accepted")
			}
		})
	}
}
