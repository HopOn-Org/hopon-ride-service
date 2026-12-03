package handlers

import (
	"net/http"

	"github.com/google/uuid"

	"hopon-ride-service/internal/adapters/inbound/http/dto"
	"hopon-ride-service/internal/application/usecase"
	"hopon-ride-service/internal/domain"
)

type InternalHandler struct {
	Service *usecase.Service
}

func (h *InternalHandler) Assign(
	w http.ResponseWriter,
	r *http.Request,
) {
	var request dto.AssignDriverRequest

	if err := readJSON(w, r, &request); err != nil {
		writeError(w, domain.ErrInvalidInput)
		return
	}

	if _, err := uuid.Parse(request.DriverID); err != nil {
		writeError(w, domain.ErrInvalidInput)
		return
	}
	if _, err := uuid.Parse(request.VehicleID); err != nil {
		writeError(w, domain.ErrInvalidInput)
		return
	}

	ride, err := h.Service.AssignDriver(
		r.Context(),
		r.PathValue("rideId"),
		request.DriverID,
		request.VehicleID,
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

func (h *InternalHandler) NoDriver(
	w http.ResponseWriter,
	r *http.Request,
) {
	ride, err := h.Service.MarkNoDriver(
		r.Context(),
		r.PathValue("rideId"),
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
