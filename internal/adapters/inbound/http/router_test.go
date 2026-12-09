package http

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"hopon-ride-service/internal/adapters/inbound/http/handlers"
	"hopon-ride-service/internal/adapters/inbound/http/middleware"
)

func TestRouterRegistersAllRoutes(t *testing.T) {
	// Construct the real router so ambiguous ServeMux patterns fail this test.
	router := NewRouter(Handlers{
		Quotes: &handlers.QuoteHandler{}, Rides: &handlers.RideHandler{},
		Drivers: &handlers.DriverHandler{}, Admin: &handlers.AdminHandler{},
		Internal: &handlers.InternalHandler{},
	}, &middleware.Auth{})
	for _, path := range []string{"/api/v1/rides/live/ride-1", "/api/v1/rides/quote/quote-1", "/api/v1/rides/ride-1/ws", "/api/v1/rides/ride-1/tracking/ws", "/internal/v1/rides/ride-1/dispatch-state"} {
		t.Run(path, func(t *testing.T) {
			response := httptest.NewRecorder()
			router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
			if response.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want authenticated route (401)", response.Code)
			}
		})
	}
}
