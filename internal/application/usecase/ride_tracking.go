package usecase

import (
	"context"
	"github.com/google/uuid"
	"hopon-ride-service/internal/application/ports"
	"hopon-ride-service/internal/domain"
	"time"
)

type RideTrackingService struct {
	Rides     ports.RideRepository
	Locations ports.DriverLocationSource
	ETA       ports.TrackingETAProvider
	GPSMaxAge time.Duration
}

func NewRideTrackingService(r ports.RideRepository, l ports.DriverLocationSource, e ports.TrackingETAProvider, age time.Duration) *RideTrackingService {
	return &RideTrackingService{Rides: r, Locations: l, ETA: e, GPSMaxAge: age}
}
func (s *RideTrackingService) AuthorizedRide(ctx context.Context, id, passenger string) (domain.Ride, error) {
	parsed, err := uuid.Parse(id)
	if err != nil || parsed == uuid.Nil {
		return domain.Ride{}, domain.ErrInvalidInput
	}
	ride, err := s.Rides.GetByID(ctx, parsed.String())
	if err != nil {
		return domain.Ride{}, err
	}
	if ride.PassengerID != passenger || ride.DriverID == nil || *ride.DriverID == "" {
		return domain.Ride{}, domain.ErrNotFound
	}
	return ride, nil
}
func (s *RideTrackingService) IsFresh(g domain.DriverGPS, now time.Time) bool {
	if !g.Valid() || s.GPSMaxAge <= 0 {
		return false
	}
	for _, stamp := range []time.Time{g.RecordedAt, g.UpdatedAt} {
		age := now.Sub(stamp)
		if age < -5*time.Second || age > s.GPSMaxAge {
			return false
		}
	}
	return true
}
func (s *RideTrackingService) DestinationFor(r domain.Ride) (domain.GeoPoint, domain.TrackingTarget, bool) {
	target, ok := domain.TrackingTargetFor(r.Status)
	if target == domain.TrackingDestination {
		return r.Dropoff, target, ok
	}
	return r.Pickup, target, ok
}
func (s *RideTrackingService) MakeUpdate(r domain.Ride, g *domain.DriverGPS, e *domain.TrackingETA, now time.Time) domain.TrackingUpdate {
	target, active := domain.TrackingTargetFor(r.Status)
	id := ""
	if r.DriverID != nil {
		id = *r.DriverID
	}
	fresh := g != nil && s.IsFresh(*g, now) && g.DriverID == id && (r.VehicleID == nil || g.VehicleID == *r.VehicleID)
	if !fresh || !active {
		g = nil
		e = nil
	}
	if r.Status == domain.RideDriverArrived {
		e = nil
	}
	return domain.TrackingUpdate{Type: "ride.tracking", RideID: r.ID, DriverID: id, RideStatus: r.Status, RideVersion: r.Version, Target: target, Location: g, ETA: e, LocationStale: active && !fresh, TrackingActive: active, SentAt: now}
}
