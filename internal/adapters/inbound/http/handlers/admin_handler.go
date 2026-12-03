package handlers

import (
	"net/http"

	"hopon-ride-service/internal/adapters/inbound/http/dto"
	"hopon-ride-service/internal/application/usecase"
	"hopon-ride-service/internal/domain"
)

type AdminHandler struct {
	Service *usecase.Service
}

func (h *AdminHandler) ListPricing(
	w http.ResponseWriter,
	r *http.Request,
) {
	rules, err := h.Service.ListPricingRules(
		r.Context(),
	)
	if err != nil {
		writeError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, rules)
}

func (h *AdminHandler) CreatePricing(
	w http.ResponseWriter,
	r *http.Request,
) {
	var request dto.CreatePricingRuleRequest

	if err := readJSON(w, r, &request); err != nil {
		writeError(w, domain.ErrInvalidInput)
		return
	}

	rule, err := h.Service.CreatePricingRule(
		r.Context(),
		domain.PricingRule{
			VehicleType: request.VehicleType,
			BaseFare: domain.Money{
				Cents: request.BaseFareCents,
			},
			PerKmRate: domain.Money{
				Cents: request.PerKmCents,
			},
			PerMinuteRate: domain.Money{
				Cents: request.PerMinuteCents,
			},
			MinimumFare: domain.Money{
				Cents: request.MinimumFareCents,
			},
		},
	)
	if err != nil {
		writeError(w, err)
		return
	}

	writeJSON(w, http.StatusCreated, rule)
}

func (h *AdminHandler) ActivatePricing(
	w http.ResponseWriter,
	r *http.Request,
) {
	err := h.Service.ActivatePricingRule(
		r.Context(),
		r.PathValue("ruleId"),
	)
	if err != nil {
		writeError(w, err)
		return
	}

	writeJSON(
		w,
		http.StatusOK,
		map[string]string{
			"status": "activated",
		},
	)
}
