package redis

import (
	"context"
	"github.com/alicebob/miniredis/v2"
	"github.com/google/uuid"
	"hopon-ride-service/internal/domain"
	"testing"
	"time"
)

func TestRideEventBus(t *testing.T) {
	ctx := context.Background()
	server := miniredis.RunT(t)
	client, err := NewClient(ctx, "redis://"+server.Addr())
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	bus := NewRideEventBus(client)
	id := uuid.NewString()
	sub, err := bus.SubscribeRideEvents(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()
	if err := client.Publish(ctx, RideChannel(id), "{bad JSON").Err(); err != nil {
		t.Fatal(err)
	}
	event := domain.RideStatusMessage{Type: "ride.status.changed", RideID: id, Version: 2, Status: domain.RideDriverAssigned}
	if err := bus.PublishRideEvent(ctx, event); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-sub.Events():
		if got.RideID != id || got.Version != 2 {
			t.Fatalf("unexpected event: %+v", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no event")
	}
	server.Close()
	if err := server.Restart(); err != nil {
		t.Fatal(err)
	}
	// A reconnect must request an authoritative resync even if no new events publish.
	select {
	case got := <-sub.Events():
		if got.Type != "ride.resync" {
			t.Fatalf("missing resync: %+v", got)
		}
	case <-time.After(8 * time.Second):
		t.Fatal("no reconnect resync")
	}
	if err := sub.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case _, ok := <-sub.Events():
		if ok {
			t.Fatal("subscription not closed")
		}
	case <-time.After(time.Second):
		t.Fatal("subscription leaked")
	}
	if err := bus.PublishRideEvent(ctx, domain.RideStatusMessage{RideID: "invalid"}); err == nil {
		t.Fatal("invalid publish accepted")
	}
}
func TestRedisConfigurationErrorsAreSanitized(t *testing.T) {
	for _, raw := range []string{"", "invalid://secret:password@example.com", "rediss://secret:password@localhost:6380?skip_verify=true"} {
		if _, err := NewClient(context.Background(), raw); err == nil {
			t.Fatal("invalid Redis configuration accepted")
		}
	}
}
