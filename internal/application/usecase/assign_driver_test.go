package usecase

import (
	"context"
	"errors"
	"github.com/google/uuid"
	"hopon-ride-service/internal/application/ports"
	"hopon-ride-service/internal/domain"
	"testing"
)

type assignmentRepository struct {
	ports.RideRepository
	ride          domain.Ride
	reads, writes int
	race          bool
	cancel        bool
}

func (r *assignmentRepository) GetByID(context.Context, string) (domain.Ride, error) {
	r.reads++
	return r.ride, nil
}
func (r *assignmentRepository) AssignDriver(_ context.Context, _ string, d, v string) (domain.Ride, error) {
	r.writes++
	r.ride.DriverID = &d
	r.ride.VehicleID = &v
	r.ride.Status = domain.RideDriverAssigned
	if r.cancel {
		r.ride.Status = domain.RideCancelled
	}
	if r.race {
		return domain.Ride{}, domain.ErrConflict
	}
	return r.ride, nil
}
func TestAssignDriverIdempotency(t *testing.T) {
	d, v := uuid.NewString(), uuid.NewString()
	rideID := uuid.NewString()
	for _, status := range []domain.RideStatus{domain.RideDriverAssigned, domain.RideDriverArrived, domain.RideInProgress, domain.RideCompleted, domain.RideCancelled, domain.RideNoDriverFound} {
		t.Run(string(status), func(t *testing.T) {
			repo := &assignmentRepository{ride: domain.Ride{Status: status, DriverID: &d, VehicleID: &v}}
			_, err := (&Service{Rides: repo}).AssignDriver(context.Background(), rideID, d, v)
			want := status != domain.RideCancelled && status != domain.RideNoDriverFound
			if (err == nil) != want || repo.writes != 0 {
				t.Fatalf("err=%v writes=%d", err, repo.writes)
			}
		})
	}
	for _, race := range []bool{false, true} {
		repo := &assignmentRepository{ride: domain.Ride{Status: domain.RideSearching}, race: race}
		got, err := (&Service{Rides: repo}).AssignDriver(context.Background(), rideID, d, v)
		if err != nil || got.Status != domain.RideDriverAssigned || repo.writes != 1 {
			t.Fatal(err)
		}
	}
	repo := &assignmentRepository{ride: domain.Ride{Status: domain.RideSearching}, race: true, cancel: true}
	if _, err := (&Service{Rides: repo}).AssignDriver(context.Background(), rideID, d, v); !errors.Is(err, domain.ErrConflict) {
		t.Fatal("cancelled race accepted")
	}
	repo = &assignmentRepository{ride: domain.Ride{Status: domain.RideDriverAssigned, DriverID: &d, VehicleID: &v}}
	if _, err := (&Service{Rides: repo}).AssignDriver(context.Background(), rideID, uuid.NewString(), v); !errors.Is(err, domain.ErrInvalidTransition) || repo.writes != 0 {
		t.Fatal("assignment replaced")
	}
}

func TestAssignDriverRejectsInvalidIDs(t *testing.T) {
	valid := uuid.NewString()
	for _, ids := range [][3]string{{"bad", valid, valid}, {valid, "bad", valid}, {valid, valid, uuid.Nil.String()}} {
		if _, err := (&Service{}).AssignDriver(context.Background(), ids[0], ids[1], ids[2]); !errors.Is(err, domain.ErrInvalidInput) {
			t.Fatal(err)
		}
	}
}
