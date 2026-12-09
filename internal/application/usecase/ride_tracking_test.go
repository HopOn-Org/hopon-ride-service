package usecase

import (
	"context"
	"errors"
	"github.com/google/uuid"
	"hopon-ride-service/internal/domain"
	"testing"
	"time"
)

func TestRideTrackingPrivacyAndFreshness(t *testing.T) {
	driver, id := uuid.NewString(), uuid.NewString()
	r := &workerRides{ride: domain.Ride{ID: id, PassengerID: "owner", DriverID: &driver, Status: domain.RideDriverAssigned, Version: 2, Pickup: domain.GeoPoint{Latitude: 6.9, Longitude: 79.8}, Dropoff: domain.GeoPoint{Latitude: 6.8, Longitude: 79.9}}}
	s := NewRideTrackingService(r, nil, nil, 30*time.Second)
	if _, err := s.AuthorizedRide(context.Background(), id, "other"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal(err)
	}
	if _, err := s.AuthorizedRide(context.Background(), id, "owner"); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	g := domain.DriverGPS{DriverID: driver, Latitude: 6.9, Longitude: 79.8, UpdatedAt: now, RecordedAt: now}
	if !s.IsFresh(g, now) {
		t.Fatal("fresh GPS rejected")
	}
	for _, stamp := range []time.Time{now.Add(-40 * time.Second), now.Add(10 * time.Second)} {
		old := g
		old.RecordedAt = stamp
		if s.IsFresh(old, now) {
			t.Fatal("stale device GPS accepted")
		}
	}
	for _, status := range []domain.RideStatus{domain.RideCompleted, domain.RideCancelled, domain.RideNoDriverFound, domain.RideSearching} {
		ride := r.ride
		ride.Status = status
		u := s.MakeUpdate(ride, &g, &domain.TrackingETA{}, now)
		if u.Location != nil || u.ETA != nil || u.TrackingActive {
			t.Fatal("terminal or unassigned coordinates exposed")
		}
	}
	other := g
	other.DriverID = uuid.NewString()
	if s.MakeUpdate(r.ride, &other, nil, now).Location != nil {
		t.Fatal("wrong driver's GPS exposed")
	}
	dest, target, active := s.DestinationFor(r.ride)
	if !active || target != domain.TrackingPickup || dest != r.ride.Pickup {
		t.Fatal("pickup target")
	}
	r.ride.Status = domain.RideInProgress
	dest, target, active = s.DestinationFor(r.ride)
	if !active || target != domain.TrackingDestination || dest != r.ride.Dropoff {
		t.Fatal("destination target")
	}
}
