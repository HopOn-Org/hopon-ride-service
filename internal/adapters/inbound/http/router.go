package http

import (
	"net/http"
	"strings"

	"hopon-ride-service/internal/adapters/inbound/http/handlers"
	"hopon-ride-service/internal/adapters/inbound/http/middleware"
)

type Handlers struct {
	RideTracking *handlers.RideTrackingHandler
	Quotes       *handlers.QuoteHandler
	Rides        *handlers.RideHandler
	Drivers      *handlers.DriverHandler
	Admin        *handlers.AdminHandler
	Internal     *handlers.InternalHandler
}

func NewRouter(
	h Handlers,
	auth *middleware.Auth,
) http.Handler {
	mux := http.NewServeMux()

	passenger := func(next http.Handler) http.Handler {
		return auth.RequireAuth(
			middleware.RequireRole("PASSENGER")(next),
		)
	}

	driver := func(next http.Handler) http.Handler {
		return auth.RequireAuth(
			middleware.RequireRole("DRIVER")(next),
		)
	}

	admin := func(next http.Handler) http.Handler {
		return auth.RequireAuth(
			middleware.RequireRole("ADMIN", "SUPER_ADMIN")(next),
		)
	}

	internal := func(next http.Handler) http.Handler {
		return auth.RequireAuth(
			middleware.RequireRole("MATCHING_SERVICE")(next),
		)
	}

	mux.HandleFunc(
		"GET /health",
		func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("OK"))
		},
	)

	// Passenger quote APIs
	mux.Handle("GET /api/v1/rides/{rideId}/tracking/ws", passenger(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h.RideTracking == nil {
			http.Error(w, "Tracking unavailable", 503)
			return
		}
		h.RideTracking.ServeHTTP(w, r)
	})))
	mux.Handle(
		"GET /api/v1/rides/live/{rideId}",
		passenger(http.HandlerFunc(h.Rides.Live)),
	)

	mux.Handle(
		"POST /api/v1/rides/quote",
		passenger(http.HandlerFunc(h.Quotes.Create)),
	)

	mux.Handle(
		"GET /api/v1/rides/quote/{quoteId}",
		passenger(http.HandlerFunc(h.Quotes.Get)),
	)

	mux.Handle(
		"POST /api/v1/rides",
		passenger(http.HandlerFunc(h.Rides.Create)),
	)

	mux.Handle(
		"GET /api/v1/rides/me",
		passenger(http.HandlerFunc(h.Rides.ListMine)),
	)

	mux.Handle(
		"GET /api/v1/rides/{rideId}",
		passenger(http.HandlerFunc(h.Rides.Get)),
	)

	mux.Handle(
		"POST /api/v1/rides/{rideId}/cancel",
		passenger(http.HandlerFunc(h.Rides.Cancel)),
	)

	// Driver APIs
	mux.Handle("GET /api/v1/driver/rides/{rideId}", driver(http.HandlerFunc(h.Drivers.Get)))
	mux.Handle(
		"GET /api/v1/driver/rides/active",
		driver(http.HandlerFunc(h.Drivers.Active)),
	)

	mux.Handle(
		"GET /api/v1/driver/rides/history",
		driver(http.HandlerFunc(h.Drivers.History)),
	)

	mux.Handle(
		"POST /api/v1/rides/{rideId}/arrive",
		driver(http.HandlerFunc(h.Drivers.Arrive)),
	)

	mux.Handle(
		"POST /api/v1/rides/{rideId}/start",
		driver(http.HandlerFunc(h.Drivers.Start)),
	)

	mux.Handle(
		"POST /api/v1/rides/{rideId}/complete",
		driver(http.HandlerFunc(h.Drivers.Complete)),
	)

	// Admin pricing APIs
	mux.Handle(
		"GET /api/v1/admin/pricing-rules",
		admin(http.HandlerFunc(h.Admin.ListPricing)),
	)

	mux.Handle(
		"POST /api/v1/admin/pricing-rules",
		admin(http.HandlerFunc(h.Admin.CreatePricing)),
	)

	mux.Handle(
		"POST /api/v1/admin/pricing-rules/{ruleId}/activate",
		admin(http.HandlerFunc(h.Admin.ActivatePricing)),
	)

	// Authenticated internal matching callbacks
	mux.Handle(
		"POST /internal/v1/rides/{rideId}/assign",
		internal(http.HandlerFunc(h.Internal.Assign)),
	)

	mux.Handle(
		"POST /internal/v1/rides/{rideId}/no-driver",
		internal(http.HandlerFunc(h.Internal.NoDriver)),
	)

	mux.Handle("GET /internal/v1/rides/{rideId}/dispatch-state", internal(http.HandlerFunc(h.Internal.DispatchState)))

	// ServeMux considers /{rideId}/ws ambiguous with /live/{rideId} and
	// /quote/{quoteId}. Route the alias separately while preserving both APIs.
	ws := passenger(http.HandlerFunc(h.Rides.WebSocket))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/api/v1/rides/") {
			id, tail, found := strings.Cut(strings.TrimPrefix(r.URL.Path, "/api/v1/rides/"), "/")
			if found && tail == "ws" && id != "" && id != "live" && id != "quote" {
				r.SetPathValue("rideId", id)
				ws.ServeHTTP(w, r)
				return
			}
		}
		mux.ServeHTTP(w, r)
	})
}
