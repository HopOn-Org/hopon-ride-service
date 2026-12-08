package handlers

import (
	"github.com/google/uuid"
	"hopon-ride-service/internal/domain"
	"net/http"
)

func (h *InternalHandler) DispatchState(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("rideId")
	if parsed, e := uuid.Parse(id); e != nil || parsed == uuid.Nil {
		writeError(w, domain.ErrInvalidInput)
		return
	}
	ride, err := h.Service.GetRide(r.Context(), id, "", true)
	if err != nil {
		writeError(w, err)
		return
	}
	driver, vehicle := "", ""
	if ride.DriverID != nil {
		driver = *ride.DriverID
	}
	if ride.VehicleID != nil {
		vehicle = *ride.VehicleID
	}
	writeJSON(w, 200, map[string]string{"status": string(ride.Status), "driver_id": driver, "vehicle_id": vehicle})
}
