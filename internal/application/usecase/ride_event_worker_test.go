package usecase

import (
	"context"
	"errors"
	"hopon-ride-service/internal/domain"
	"testing"
	"time"
)

type statusEventRepository struct {
	events             []domain.RideStatusEvent
	delivered, retried int
	next               time.Time
	saveErr            error
}

func (r *statusEventRepository) ClaimPending(context.Context, int, time.Duration) ([]domain.RideStatusEvent, error) {
	if len(r.events) == 0 {
		return nil, nil
	}
	e := r.events[0]
	r.events = r.events[1:]
	return []domain.RideStatusEvent{e}, nil
}
func (r *statusEventRepository) MarkDelivered(context.Context, string, string) error {
	r.delivered++
	return r.saveErr
}
func (r *statusEventRepository) Retry(_ context.Context, _, _ string, next time.Time, _ string) error {
	r.retried++
	r.next = next
	return r.saveErr
}

type statusEventPublisher struct {
	messages []domain.RideStatusMessage
	err      error
	timeout  bool
}

func (p *statusEventPublisher) PublishRideEvent(ctx context.Context, m domain.RideStatusMessage) error {
	p.messages = append(p.messages, m)
	if p.timeout {
		<-ctx.Done()
		return ctx.Err()
	}
	return p.err
}
func TestRideEventWorker(t *testing.T) {
	for _, name := range []string{"publish", "retry", "timeout", "lease conflict"} {
		t.Run(name, func(t *testing.T) {
			previous := "SEARCHING"
			event := domain.RideStatusEvent{ID: "event", RideID: "ride", RideVersion: 2, PreviousStatus: &previous, Status: domain.RideDriverAssigned, LockToken: "lease", Attempts: 1, CreatedAt: time.Now()}
			repo := &statusEventRepository{events: []domain.RideStatusEvent{event}}
			publisher := &statusEventPublisher{}
			if name == "retry" {
				publisher.err = errors.New("offline")
			}
			if name == "timeout" {
				publisher.timeout = true
			}
			if name == "lease conflict" {
				repo.saveErr = domain.ErrConflict
			}
			cfg := DefaultRideEventWorkerConfig()
			cfg.PublishTimeout = 10 * time.Millisecond
			worker := NewRideEventWorker(repo, publisher, nil, cfg)
			before := time.Now()
			err := worker.ProcessOnce(context.Background())
			if !errors.Is(err, repo.saveErr) {
				t.Fatal(err)
			}
			if len(publisher.messages) != 1 {
				t.Fatal("missing publication")
			}
			message := publisher.messages[0]
			if message.Type != "ride.status.changed" || message.Version != 2 || message.PreviousStatus == nil || *message.PreviousStatus != previous || message.OccurredAt != event.CreatedAt {
				t.Fatalf("incorrect message: %+v", message)
			}
			if name == "retry" || name == "timeout" {
				if repo.delivered != 0 || repo.retried != 1 || repo.next.Before(before.Add(2*time.Second)) {
					t.Fatal("failed publication acknowledged or not backed off")
				}
			} else if repo.delivered != 1 || repo.retried != 0 {
				t.Fatal("publication not acknowledged")
			}
		})
	}
}
func TestRideEventRetryBoundsAndConfig(t *testing.T) {
	worker := NewRideEventWorker(&statusEventRepository{}, &statusEventPublisher{}, nil, DefaultRideEventWorkerConfig())
	for i, want := range []time.Duration{2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second, 32 * time.Second, 60 * time.Second, 60 * time.Second} {
		if got := worker.retryDelay(i + 1); got != want {
			t.Fatalf("attempt %d: %s", i+1, got)
		}
	}
	if worker.retryDelay(1000000) != 60*time.Second {
		t.Fatal("retry not capped")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := worker.Run(ctx); err != nil {
		t.Fatal(err)
	}
	worker.Config.LeaseDuration = time.Second
	if err := worker.ProcessOnce(context.Background()); err == nil {
		t.Fatal("invalid lease accepted")
	}
}
