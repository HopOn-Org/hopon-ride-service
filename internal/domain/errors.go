package domain

import "errors"

var (
	ErrNotFound            = errors.New("resource not found")
	ErrForbidden           = errors.New("forbidden")
	ErrInvalidInput        = errors.New("invalid input")
	ErrInvalidTransition   = errors.New("invalid ride state transition")
	ErrQuoteExpired        = errors.New("fare quote expired")
	ErrQuoteUsed           = errors.New("fare quote already used")
	ErrPricingNotFound     = errors.New("pricing rule not found")
	ErrActiveRideExists    = errors.New("active ride already exists")
	ErrConflict            = errors.New("concurrent modification")
	ErrRouteUnavailable    = errors.New("route provider unavailable")
	ErrMatchingFailed      = errors.New("matching dispatch failed")
	ErrIdentityUnavailable = errors.New("driver identity service unavailable")
)
