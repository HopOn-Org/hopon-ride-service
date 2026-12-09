package integration_test

import (
	"context"
	"errors"
	"github.com/google/uuid"
	"hopon-ride-service/internal/application/ports"
	"hopon-ride-service/internal/application/usecase"
	"hopon-ride-service/internal/domain"
	"sync"
	"testing"
	"time"
)

type lifecycleRepository struct {
	ports.RideRepository
	mu          sync.Mutex
	ride        domain.Ride
	transitions int
	conflict    bool
}

func (r *lifecycleRepository) GetByID(context.Context, string) (domain.Ride, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.ride, nil
}
func (r *lifecycleRepository) Transition(_ context.Context, _ string, expected, next domain.RideStatus, _ string, _ *string, fare *domain.Money) (domain.Ride, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ride.Status != expected {
		return domain.Ride{}, domain.ErrConflict
	}
	r.ride.Status = next
	r.ride.Version++
	r.transitions++
	now := time.Now().UTC()
	switch next {
	case domain.RideDriverArrived:
		r.ride.ArrivedAt = &now
	case domain.RideInProgress:
		r.ride.StartedAt = &now
	case domain.RideCompleted:
		r.ride.CompletedAt = &now
		r.ride.FinalFare = fare
	}
	if r.conflict {
		return domain.Ride{}, domain.ErrConflict
	}
	return r.ride, nil
}
func lifecycleFixture(status domain.RideStatus) (*usecase.Service, *lifecycleRepository, string, string) {
	driver, id := uuid.NewString(), uuid.NewString()
	r := &lifecycleRepository{ride: domain.Ride{ID: id, DriverID: &driver, Status: status, Version: 2, EstimatedFare: domain.Money{Cents: 125000}}}
	return &usecase.Service{Rides: r}, r, id, driver
}
func TestCompleteTripLifecycle(t *testing.T) {
	s, r, id, driver := lifecycleFixture(domain.RideDriverAssigned)
	ctx := context.Background()
	for _, action := range []func(context.Context, string, string) (domain.Ride, error){s.DriverArrived, s.StartRide, s.CompleteRide} {
		for retry := 0; retry < 2; retry++ {
			if _, err := action(ctx, id, driver); err != nil {
				t.Fatal(err)
			}
		}
	}
	ride, _ := r.GetByID(ctx, id)
	if ride.Status != domain.RideCompleted || ride.Version != 5 || r.transitions != 3 || ride.FinalFare == nil || ride.FinalFare.Cents != 125000 || ride.ArrivedAt == nil || ride.StartedAt == nil || ride.CompletedAt == nil {
		t.Fatalf("lifecycle result: %+v", ride)
	}
	// Repeating completion must retain the already persisted fare.
	r.mu.Lock()
	r.ride.EstimatedFare.Cents = 999999
	r.mu.Unlock()
	again, err := s.CompleteRide(ctx, id, driver)
	if err != nil || again.FinalFare.Cents != 125000 || r.transitions != 3 {
		t.Fatal("completion changed final fare", err)
	}
}
func TestDriverLifecycleAuthorizationAndInvalidStates(t *testing.T) {
	for _, name := range []string{"arrive", "start", "complete"} {
		t.Run(name, func(t *testing.T) {
			s, r, id, driver := lifecycleFixture(domain.RideDriverAssigned)
			action := s.DriverArrived
			expected := domain.RideDriverAssigned
			target := domain.RideDriverArrived
			if name == "start" {
				action = s.StartRide
				expected = domain.RideDriverArrived
				target = domain.RideInProgress
			}
			if name == "complete" {
				action = s.CompleteRide
				expected = domain.RideInProgress
				target = domain.RideCompleted
			}
			r.ride.Status = expected
			if _, err := action(context.Background(), id, uuid.NewString()); !errors.Is(err, domain.ErrForbidden) {
				t.Fatal("wrong driver", err)
			}
			if _, err := action(context.Background(), "invalid", driver); !errors.Is(err, domain.ErrInvalidInput) {
				t.Fatal(err)
			}
			for _, invalid := range []domain.RideStatus{domain.RideSearching, domain.RideCancelled, domain.RideNoDriverFound} {
				r.ride.Status = invalid
				if _, err := action(context.Background(), id, driver); !errors.Is(err, domain.ErrInvalidTransition) {
					t.Fatal("invalid transition", err)
				}
			}
			r.ride.Status = expected
			r.conflict = true
			if got, err := action(context.Background(), id, driver); err != nil || got.Status != target {
				t.Fatal("concurrent success not recovered", err)
			}
			if r.transitions != 1 {
				t.Fatal("unexpected writes")
			}
		})
	}
	s, _, id, driver := lifecycleFixture(domain.RideDriverAssigned)
	if _, err := s.StartRide(context.Background(), id, driver); !errors.Is(err, domain.ErrInvalidTransition) {
		t.Fatal("start skipped arrival", err)
	}
	if _, err := s.CompleteRide(context.Background(), id, driver); !errors.Is(err, domain.ErrInvalidTransition) {
		t.Fatal("complete skipped start", err)
	}
}
func TestConcurrentDriverLifecycleCommands(t *testing.T) {
	for _, status := range []domain.RideStatus{domain.RideDriverAssigned, domain.RideDriverArrived, domain.RideInProgress} {
		t.Run(string(status), func(t *testing.T) {
			s, r, id, driver := lifecycleFixture(status)
			action := s.DriverArrived
			if status == domain.RideDriverArrived {
				action = s.StartRide
			}
			if status == domain.RideInProgress {
				action = s.CompleteRide
			}
			var wg sync.WaitGroup
			for i := 0; i < 10; i++ {
				wg.Add(1)
				go func() {
					defer wg.Done()
					if _, err := action(context.Background(), id, driver); err != nil {
						t.Error(err)
					}
				}()
			}
			wg.Wait()
			if r.transitions != 1 {
				t.Fatalf("duplicate transitions: %d", r.transitions)
			}
		})
	}
}
