package handlers

import (
	"encoding/json"
	"errors"
	"net/http"

	"hopon-ride-service/internal/adapters/inbound/http/dto"
	"hopon-ride-service/internal/adapters/inbound/http/middleware"
	"hopon-ride-service/internal/application/usecase"
	"hopon-ride-service/internal/domain"
)

type QuoteHandler struct {
	Service *usecase.Service
}

func writeJSON(
	w http.ResponseWriter,
	status int,
	value any,
) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func readJSON(
	w http.ResponseWriter,
	r *http.Request,
	value any,
) error {
	r.Body = http.MaxBytesReader(
		w, r.Body, 64*1024,
	)

	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	return decoder.Decode(value)
}

func writeError(
	w http.ResponseWriter,
	err error,
) {
	status := http.StatusInternalServerError
	code := "INTERNAL_ERROR"

	switch {
	case errors.Is(err, domain.ErrInvalidInput):
		status = http.StatusBadRequest
		code = "INVALID_INPUT"

	case errors.Is(err, domain.ErrNotFound):
		status = http.StatusNotFound
		code = "NOT_FOUND"

	case errors.Is(err, domain.ErrForbidden):
		status = http.StatusForbidden
		code = "FORBIDDEN"

	case errors.Is(err, domain.ErrQuoteExpired):
		status = http.StatusGone
		code = "QUOTE_EXPIRED"

	case errors.Is(err, domain.ErrQuoteUsed):
		status = http.StatusConflict
		code = "QUOTE_USED"

	case errors.Is(err, domain.ErrActiveRideExists):
		status = http.StatusConflict
		code = "ACTIVE_RIDE_EXISTS"

	case errors.Is(err, domain.ErrConflict):
		status = http.StatusConflict
		code = "CONFLICT"

	case errors.Is(err, domain.ErrInvalidTransition):
		status = http.StatusConflict
		code = "INVALID_RIDE_TRANSITION"

	case errors.Is(err, domain.ErrPricingNotFound):
		status = http.StatusUnprocessableEntity
		code = "PRICING_NOT_FOUND"

	case errors.Is(err, domain.ErrRouteUnavailable):
		status = http.StatusServiceUnavailable
		code = "ROUTE_UNAVAILABLE"
	case errors.Is(err, domain.ErrIdentityUnavailable):
		status = http.StatusServiceUnavailable
		code = "DRIVER_IDENTITY_UNAVAILABLE"
	}

	writeJSON(w, status, map[string]any{
		"error": map[string]string{
			"code":    code,
			"message": code,
		},
	})
}

func (h *QuoteHandler) Create(
	w http.ResponseWriter,
	r *http.Request,
) {
	claims, _ := middleware.GetClaims(r.Context())

	var request dto.CreateQuoteRequest

	if err := readJSON(w, r, &request); err != nil {
		writeError(w, domain.ErrInvalidInput)
		return
	}

	quote, err := h.Service.CreateQuote(
		r.Context(),
		claims.UserID,
		request.Pickup,
		request.Dropoff,
	)
	if err != nil {
		writeError(w, err)
		return
	}

	writeJSON(
		w,
		http.StatusCreated,
		dto.ToQuoteResponse(quote),
	)
}

func (h *QuoteHandler) Get(
	w http.ResponseWriter,
	r *http.Request,
) {
	claims, _ := middleware.GetClaims(r.Context())

	quote, err := h.Service.GetQuote(
		r.Context(),
		r.PathValue("quoteId"),
		claims.UserID,
	)
	if err != nil {
		writeError(w, err)
		return
	}

	writeJSON(
		w,
		http.StatusOK,
		dto.ToQuoteResponse(quote),
	)
}
