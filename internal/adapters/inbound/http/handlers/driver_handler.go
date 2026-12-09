package handlers

import (
	"errors"
	"github.com/google/uuid"
	"hopon-ride-service/internal/adapters/inbound/http/dto"
	"hopon-ride-service/internal/adapters/inbound/http/middleware"
	"hopon-ride-service/internal/application/ports"
	"hopon-ride-service/internal/application/usecase"
	"hopon-ride-service/internal/domain"
	"net/http"
	"strings"
)

type DriverHandler struct {
	Service  *usecase.Service
	Identity ports.DriverIdentityResolver
}

func (h *DriverHandler) driverID(w http.ResponseWriter, r *http.Request) (string, bool) {
	claims, ok := middleware.GetClaims(r.Context())
	parts := strings.Fields(r.Header.Get("Authorization"))
	if !ok || !claims.Roles["DRIVER"] || len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return "", false
	}
	if h.Identity == nil {
		writeError(w, domain.ErrIdentityUnavailable)
		return "", false
	}
	id, err := h.Identity.ResolveDriver(r.Context(), parts[1])
	if err != nil {
		writeError(w, err)
		return "", false
	}
	return id, true
}
func (h *DriverHandler) Get(w http.ResponseWriter, r *http.Request) {
	driver, ok := h.driverID(w, r)
	if !ok {
		return
	}
	id, err := uuid.Parse(r.PathValue("rideId"))
	if err != nil || id == uuid.Nil {
		writeError(w, domain.ErrInvalidInput)
		return
	}
	ride, err := h.Service.GetRide(r.Context(), id.String(), driver, false)
	if err != nil {
		writeError(w, err)
		return
	}
	if !ride.AssignedToDriver(driver) {
		writeError(w, domain.ErrNotFound)
		return
	}
	writeJSON(w, http.StatusOK, dto.ToRideResponse(ride))
}
func (h *DriverHandler) Active(w http.ResponseWriter, r *http.Request) {
	driver, ok := h.driverID(w, r)
	if !ok {
		return
	}
	ride, err := h.Service.GetActiveDriverRide(r.Context(), driver)
	if errors.Is(err, domain.ErrNotFound) {
		writeJSON(w, http.StatusOK, map[string]any{"ride": nil})
		return
	}
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ride": dto.ToRideResponse(ride)})
}
func (h *DriverHandler) History(w http.ResponseWriter, r *http.Request) {
	driver, ok := h.driverID(w, r)
	if !ok {
		return
	}
	rides, err := h.Service.ListDriverRides(r.Context(), driver)
	if err != nil {
		writeError(w, err)
		return
	}
	result := make([]dto.RideResponse, 0, len(rides))
	for _, ride := range rides {
		result = append(result, dto.ToRideResponse(ride))
	}
	writeJSON(w, http.StatusOK, result)
}
func (h *DriverHandler) Arrive(w http.ResponseWriter, r *http.Request) {
	driver, ok := h.driverID(w, r)
	if !ok {
		return
	}
	ride, err := h.Service.DriverArrived(r.Context(), r.PathValue("rideId"), driver)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, dto.ToRideResponse(ride))
}
func (h *DriverHandler) Start(w http.ResponseWriter, r *http.Request) {
	driver, ok := h.driverID(w, r)
	if !ok {
		return
	}
	ride, err := h.Service.StartRide(r.Context(), r.PathValue("rideId"), driver)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, dto.ToRideResponse(ride))
}
func (h *DriverHandler) Complete(w http.ResponseWriter, r *http.Request) {
	driver, ok := h.driverID(w, r)
	if !ok {
		return
	}
	ride, err := h.Service.CompleteRide(r.Context(), r.PathValue("rideId"), driver)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, dto.ToRideResponse(ride))
}
