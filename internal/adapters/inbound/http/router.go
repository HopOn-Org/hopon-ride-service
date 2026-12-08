package http

import (
	"net/http"

	"hopon-ride-service/internal/adapters/inbound/http/handlers"
	"hopon-ride-service/internal/adapters/inbound/http/middleware"
)

type Handlers struct {
	Quotes   *handlers.QuoteHandler
	Rides    *handlers.RideHandler
	Drivers  *handlers.DriverHandler
	Admin    *handlers.AdminHandler
	Internal *handlers.InternalHandler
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

	return mux
}
