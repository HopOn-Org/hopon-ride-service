package usecase

import (
	"context"
	"errors"
	"testing"

	"hopon-ride-service/internal/application/ports"
	"hopon-ride-service/internal/domain"
)

type cancelRepository struct {
	ports.RideRepository
	ride         domain.Ride
	transitioned bool
	conflict     bool
}

func (r *cancelRepository) GetByID(context.Context, string) (domain.Ride, error) {
	return r.ride, nil
}

func (r *cancelRepository) Transition(_ context.Context, id string, expected, next domain.RideStatus, actor string, reason *string, _ *domain.Money) (domain.Ride, error) {
	r.transitioned = true
	if r.conflict {
		return domain.Ride{}, domain.ErrConflict
	}
	if expected != r.ride.Status || actor != r.ride.PassengerID || id != r.ride.ID {
		return domain.Ride{}, domain.ErrConflict
	}
	r.ride.Status = next
	r.ride.Version++
	r.ride.CancellationReason = reason
	return r.ride, nil
}

func TestCancelSearch(t *testing.T) {
	for _, test := range []struct {
		name       string
		status     domain.RideStatus
		passenger  string
		conflict   bool
		want       error
		transition bool
	}{
		{"searching", domain.RideSearching, "owner", false, nil, true},
		{"requested", domain.RideRequested, "owner", false, nil, true},
		{"already cancelled", domain.RideCancelled, "owner", false, nil, false},
		{"other passenger", domain.RideSearching, "other", false, domain.ErrForbidden, false},
		{"assigned", domain.RideDriverAssigned, "owner", false, domain.ErrInvalidTransition, false},
		{"acceptance race", domain.RideSearching, "owner", true, domain.ErrConflict, true},
		{"no driver", domain.RideNoDriverFound, "owner", false, domain.ErrInvalidTransition, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			repo := &cancelRepository{ride: domain.Ride{ID: "ride", PassengerID: "owner", Status: test.status, Version: 1}, conflict: test.conflict}
			service := &Service{Rides: repo}
			ride, err := service.CancelSearch(context.Background(), "ride", test.passenger, " Cancel search ")
			if !errors.Is(err, test.want) {
				t.Fatalf("error = %v, want %v", err, test.want)
			}
			if repo.transitioned != test.transition {
				t.Fatalf("transitioned = %v", repo.transitioned)
			}
			if err == nil && ride.Status != domain.RideCancelled {
				t.Fatalf("status = %s", ride.Status)
			}
		})
	}
}
