package handlers

import (
	"hopon-ride-service/internal/application/ports"
	"log/slog"
	"net/http"
	"time"

	"hopon-ride-service/internal/adapters/inbound/http/dto"
	"hopon-ride-service/internal/adapters/inbound/http/middleware"
	"hopon-ride-service/internal/application/usecase"
	"hopon-ride-service/internal/domain"
)

type RideHandler struct {
	Service          *usecase.Service
	Logger           *slog.Logger
	RideEvents       ports.RideEventSubscriber
	AllowedOrigins   map[string]bool
	LiveSyncInterval time.Duration
}

func (h *RideHandler) Create(
	w http.ResponseWriter,
	r *http.Request,
) {
	claims, _ := middleware.GetClaims(r.Context())

	var request dto.CreateRideRequest

	if err := readJSON(w, r, &request); err != nil {
		writeError(w, domain.ErrInvalidInput)
		return
	}

	ride, err := h.Service.CreateRide(
		r.Context(),
		claims.UserID,
		request.QuoteID,
		request.VehicleType,
		request.PaymentMethod,
	)
	if err != nil {
		writeError(w, err)
		return
	}

	writeJSON(
		w,
		http.StatusCreated,
		dto.ToRideResponse(ride),
	)
}

func (h *RideHandler) Get(
	w http.ResponseWriter,
	r *http.Request,
) {
	claims, _ := middleware.GetClaims(r.Context())

	ride, err := h.Service.GetRide(
		r.Context(),
		r.PathValue("rideId"),
		claims.UserID,
		false,
	)
	if err != nil {
		writeError(w, err)
		return
	}

	writeJSON(
		w,
		http.StatusOK,
		dto.ToRideResponse(ride),
	)
}

func (h *RideHandler) ListMine(
	w http.ResponseWriter,
	r *http.Request,
) {
	claims, _ := middleware.GetClaims(r.Context())

	rides, err := h.Service.ListPassengerRides(
		r.Context(),
		claims.UserID,
	)
	if err != nil {
		writeError(w, err)
		return
	}

	result := make(
		[]dto.RideResponse,
		0,
		len(rides),
	)

	for _, ride := range rides {
		result = append(
			result,
			dto.ToRideResponse(ride),
		)
	}

	writeJSON(w, http.StatusOK, result)
}

func (h *RideHandler) Cancel(
	w http.ResponseWriter,
	r *http.Request,
) {
	claims, _ := middleware.GetClaims(r.Context())

	var request dto.CancelRideRequest

	if err := readJSON(w, r, &request); err != nil {
		writeError(w, domain.ErrInvalidInput)
		return
	}

	cancel := h.Service.CancelRide
	if request.OnlySearching {
		cancel = h.Service.CancelSearch
	}
	ride, err := cancel(
		r.Context(),
		r.PathValue("rideId"),
		claims.UserID,
		request.Reason,
	)
	if err != nil {
		logger := h.Logger
		if logger == nil {
			logger = slog.Default()
		}
		logger.ErrorContext(r.Context(), "Ride cancellation failed",
			"ride_id", r.PathValue("rideId"),
			"only_searching", request.OnlySearching,
			"error", err,
		)
		writeError(w, err)
		return
	}

	writeJSON(
		w,
		http.StatusOK,
		dto.ToRideResponse(ride),
	)
}
