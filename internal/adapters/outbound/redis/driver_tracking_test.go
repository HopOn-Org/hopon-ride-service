package redis

import (
	"context"
	"fmt"
	"github.com/alicebob/miniredis/v2"
	"github.com/google/uuid"
	"testing"
	"time"
)

func TestDriverTrackingStoredContract(t *testing.T) {
	ctx := context.Background()
	server := miniredis.RunT(t)
	c, err := NewClient(ctx, "redis://"+server.Addr())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	source := NewDriverTrackingSource(c)
	id := uuid.NewString()
	now := time.Now().Truncate(time.Millisecond)
	if err := c.HSet(ctx, "driver:"+id+":state", "lat", "6.9", "lng", "79.8", "recorded_at", now.UnixMilli(), "updated_at", now.UnixMilli(), "vehicle_id", "vehicle").Err(); err != nil {
		t.Fatal(err)
	}
	gps, err := source.GetLatest(ctx, id)
	if err != nil || gps.RecordedAt.UnixMilli() != now.UnixMilli() || gps.Latitude != 6.9 {
		t.Fatal(gps, err)
	}
	sub, err := source.Subscribe(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()
	body := fmt.Sprintf(`{"driver_id":%q,"vehicle_id":"vehicle","latitude":6.91,"longitude":79.8,"updated_at_ms":%d,"recorded_at_ms":%d}`, id, now.UnixMilli()+1, now.UnixMilli()+1)
	if err := c.Publish(ctx, DriverLocationChannel(id), body).Err(); err != nil {
		t.Fatal(err)
	}
	select {
	case g := <-sub.Messages():
		if g.Latitude != 6.91 {
			t.Fatal(g)
		}
	case <-time.After(time.Second):
		t.Fatal("no GPS event")
	}
	if err := sub.Close(); err != nil {
		t.Fatal(err)
	}
}
