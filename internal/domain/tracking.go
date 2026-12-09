package domain

import "time"

type TrackingTarget string

const (
	TrackingPickup      TrackingTarget = "PICKUP"
	TrackingDestination TrackingTarget = "DESTINATION"
)

type DriverGPS struct {
	DriverID   string    `json:"driver_id"`
	VehicleID  string    `json:"-"`
	Latitude   float64   `json:"latitude"`
	Longitude  float64   `json:"longitude"`
	UpdatedAt  time.Time `json:"updated_at"`
	RecordedAt time.Time `json:"recorded_at"`
}

func (g DriverGPS) Point() GeoPoint { return GeoPoint{Latitude: g.Latitude, Longitude: g.Longitude} }
func (g DriverGPS) Valid() bool {
	return g.DriverID != "" && !g.UpdatedAt.IsZero() && !g.RecordedAt.IsZero() && g.Point().Validate() == nil
}

type TrackingETA struct {
	DurationSeconds int64     `json:"duration_seconds"`
	DistanceMeters  int64     `json:"distance_meters"`
	EncodedPolyline string    `json:"encoded_polyline,omitempty"`
	CalculatedAt    time.Time `json:"calculated_at"`
}
type TrackingUpdate struct {
	Type           string         `json:"type"`
	RideID         string         `json:"ride_id"`
	DriverID       string         `json:"driver_id"`
	RideStatus     RideStatus     `json:"ride_status"`
	RideVersion    int            `json:"ride_version"`
	Target         TrackingTarget `json:"target"`
	Location       *DriverGPS     `json:"location,omitempty"`
	ETA            *TrackingETA   `json:"eta,omitempty"`
	LocationStale  bool           `json:"location_stale"`
	TrackingActive bool           `json:"tracking_active"`
	SentAt         time.Time      `json:"sent_at"`
}

func TrackingTargetFor(status RideStatus) (TrackingTarget, bool) {
	switch status {
	case RideDriverAssigned, RideDriverArrived:
		return TrackingPickup, true
	case RideInProgress:
		return TrackingDestination, true
	default:
		return "", false
	}
}
