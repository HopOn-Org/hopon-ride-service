package usecase

import (
	"context"
	"errors"
	"hopon-ride-service/internal/application/ports"
	"hopon-ride-service/internal/domain"
	"testing"
)

type cancellationNotifier struct {
	repo         *cancelRepository
	calls        int
	beforeCommit bool
}

func (n *cancellationNotifier) RequestMatch(context.Context, ports.MatchRequest) error { return nil }
func (n *cancellationNotifier) CancelMatch(ctx context.Context, _ string) error {
	n.calls++
	n.beforeCommit = n.repo.ride.Status != domain.RideCancelled
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return errors.New("network unavailable")
}
func TestDispatchCancellationAfterCommitAndIdempotentRetry(t *testing.T) {
	r := &cancelRepository{ride: domain.Ride{ID: "ride", PassengerID: "owner", Status: domain.RideSearching}}
	n := &cancellationNotifier{repo: r}
	s := &Service{Rides: r, Matching: n}
	for i := 0; i < 2; i++ {
		ride, e := s.CancelSearch(context.Background(), "ride", "owner", "cancel")
		if e != nil || ride.Status != domain.RideCancelled {
			t.Fatal("notification failure rolled back cancellation", e)
		}
	}
	if n.calls != 2 || n.beforeCommit {
		t.Fatal("notification not after commit")
	}
	r.ride.Status = domain.RideSearching
	r.conflict = true
	if _, e := s.CancelSearch(context.Background(), "ride", "owner", "cancel"); !errors.Is(e, domain.ErrConflict) {
		t.Fatal(e)
	}
	if n.calls != 2 {
		t.Fatal("failed transaction notified matching")
	}
}

type noDriverRepository struct {
	ports.RideRepository
	ride   domain.Ride
	writes int
	race   bool
}

func (r *noDriverRepository) GetByID(context.Context, string) (domain.Ride, error) {
	return r.ride, nil
}
func (r *noDriverRepository) Transition(_ context.Context, _ string, _ domain.RideStatus, next domain.RideStatus, _ string, _ *string, _ *domain.Money) (domain.Ride, error) {
	r.writes++
	r.ride.Status = next
	if r.race {
		return domain.Ride{}, domain.ErrConflict
	}
	return r.ride, nil
}
func TestDispatchNoDriverCallbackIdempotency(t *testing.T) {
	for _, race := range []bool{false, true} {
		r := &noDriverRepository{ride: domain.Ride{Status: domain.RideSearching}, race: race}
		s := &Service{Rides: r}
		for i := 0; i < 2; i++ {
			ride, e := s.MarkNoDriver(context.Background(), "ride")
			if e != nil || ride.Status != domain.RideNoDriverFound {
				t.Fatal(e)
			}
		}
		if r.writes != 1 {
			t.Fatal("duplicate transition")
		}
	}
	for _, status := range []domain.RideStatus{domain.RideCancelled, domain.RideDriverAssigned} {
		r := &noDriverRepository{ride: domain.Ride{Status: status}}
		if _, e := (&Service{Rides: r}).MarkNoDriver(context.Background(), "ride"); !errors.Is(e, domain.ErrInvalidTransition) || r.writes != 0 {
			t.Fatal("terminal ride overwritten", e)
		}
	}
}
