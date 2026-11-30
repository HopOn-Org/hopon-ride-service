package domain

import (
	"errors"
	"math"
)

type GeoPoint struct {
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

func (p GeoPoint) Validate() error {
	if math.IsNaN(p.Latitude) ||
		math.IsInf(p.Latitude, 0) ||
		p.Latitude < -90 || p.Latitude > 90 {
		return errors.New("invalid latitude")
	}

	if math.IsNaN(p.Longitude) ||
		math.IsInf(p.Longitude, 0) ||
		p.Longitude < -180 || p.Longitude > 180 {
		return errors.New("invalid longitude")
	}

	return nil
}

func (p GeoPoint) Equal(other GeoPoint) bool {
	return p.Latitude == other.Latitude &&
		p.Longitude == other.Longitude
}
