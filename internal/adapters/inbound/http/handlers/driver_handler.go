package handlers

import (
	"net/http"

	"hopon-ride-service/internal/adapters/inbound/http/dto"
	"hopon-ride-service/internal/adapters/inbound/http/middleware"
	"hopon-ride-service/internal/application/usecase"
)

type DriverHandler struct {
	Service *usecase.Service
}

func (h *DriverHandler) Arrive(
	w http.ResponseWriter,
	r *http.Request,
) {
	claims, _ := middleware.GetClaims(r.Context())

	ride, err := h.Service.DriverArrived(
		r.Context(),
		r.PathValue("rideId"),
		claims.UserID,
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

func (h *DriverHandler) Start(
	w http.ResponseWriter,
	r *http.Request,
) {
	claims, _ := middleware.GetClaims(r.Context())

	ride, err := h.Service.StartRide(
		r.Context(),
		r.PathValue("rideId"),
		claims.UserID,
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

func (h *DriverHandler) Complete(
	w http.ResponseWriter,
	r *http.Request,
) {
	claims, _ := middleware.GetClaims(r.Context())

	ride, err := h.Service.CompleteRide(
		r.Context(),
		r.PathValue("rideId"),
		claims.UserID,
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

func (h *DriverHandler) Active(
	w http.ResponseWriter,
	r *http.Request,
) {
	claims, _ := middleware.GetClaims(r.Context())

	ride, err := h.Service.GetActiveDriverRide(
		r.Context(),
		claims.UserID,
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

func (h *DriverHandler) History(
	w http.ResponseWriter,
	r *http.Request,
) {
	claims, _ := middleware.GetClaims(r.Context())

	rides, err := h.Service.ListDriverRides(
		r.Context(),
		claims.UserID,
	)
	if err != nil {
		writeError(w, err)
		return
	}

	result := make([]dto.RideResponse, 0, len(rides))

	for _, ride := range rides {
		result = append(
			result,
			dto.ToRideResponse(ride),
		)
	}

	writeJSON(w, http.StatusOK, result)
}
