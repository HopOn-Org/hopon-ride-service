package redis

import (
	"context"
	"encoding/json"
	"github.com/google/uuid"
	goredis "github.com/redis/go-redis/v9"
	"hopon-ride-service/internal/application/ports"
	"hopon-ride-service/internal/domain"
	"strconv"
	"sync"
	"time"
)

type DriverTrackingSource struct{ Client *goredis.Client }

func NewDriverTrackingSource(c *goredis.Client) *DriverTrackingSource {
	return &DriverTrackingSource{Client: c}
}
func DriverLocationChannel(id string) string { return "hopon:driver:" + id + ":location" }
func parseGPSTime(raw string) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339Nano, raw); err == nil {
		return t.UTC(), nil
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || n <= 0 {
		return time.Time{}, domain.ErrInvalidInput
	}
	if n >= 1000000000000 {
		return time.UnixMilli(n).UTC(), nil
	}
	return time.Unix(n, 0).UTC(), nil
}
func (s *DriverTrackingSource) GetLatest(ctx context.Context, id string) (domain.DriverGPS, error) {
	parsed, err := uuid.Parse(id)
	if err != nil || parsed == uuid.Nil {
		return domain.DriverGPS{}, domain.ErrInvalidInput
	}
	id = parsed.String()
	v, err := s.Client.HGetAll(ctx, "driver:"+id+":state").Result()
	if err != nil {
		return domain.DriverGPS{}, err
	}
	if len(v) == 0 || v["availability"] == "OFFLINE" {
		return domain.DriverGPS{}, domain.ErrNotFound
	}
	lat, e1 := strconv.ParseFloat(v["lat"], 64)
	lng, e2 := strconv.ParseFloat(v["lng"], 64)
	updated, e3 := parseGPSTime(v["updated_at"])
	recorded, e4 := parseGPSTime(v["recorded_at"])
	g := domain.DriverGPS{DriverID: id, VehicleID: v["vehicle_id"], Latitude: lat, Longitude: lng, UpdatedAt: updated, RecordedAt: recorded}
	if e1 != nil || e2 != nil || e3 != nil || e4 != nil || !g.Valid() {
		return domain.DriverGPS{}, domain.ErrInvalidInput
	}
	return g, nil
}

type driverSubscription struct {
	pubsub *goredis.PubSub
	out    chan domain.DriverGPS
	cancel context.CancelFunc
	done   chan struct{}
	once   sync.Once
	err    error
}

func (s *driverSubscription) Messages() <-chan domain.DriverGPS { return s.out }
func (s *driverSubscription) Close() error {
	s.once.Do(func() { s.cancel(); s.err = s.pubsub.Close(); <-s.done })
	return s.err
}
func (s *DriverTrackingSource) Subscribe(ctx context.Context, id string) (ports.DriverLocationSubscription, error) {
	parsed, err := uuid.Parse(id)
	if err != nil || parsed == uuid.Nil {
		return nil, domain.ErrInvalidInput
	}
	id = parsed.String()
	ctx, cancel := context.WithCancel(ctx)
	p := s.Client.Subscribe(ctx, DriverLocationChannel(id))
	ready, stop := context.WithTimeout(ctx, 5*time.Second)
	_, err = p.Receive(ready)
	stop()
	if err != nil {
		cancel()
		p.Close()
		return nil, err
	}
	sub := &driverSubscription{pubsub: p, out: make(chan domain.DriverGPS, 1), cancel: cancel, done: make(chan struct{})}
	incoming := p.ChannelWithSubscriptions()
	go func() {
		defer close(sub.done)
		defer close(sub.out)
		var last time.Time
		for {
			select {
			case <-ctx.Done():
				return
			case msg, ok := <-incoming:
				if !ok {
					return
				}
				var g domain.DriverGPS
				switch m := msg.(type) {
				case *goredis.Subscription:
					load, c := context.WithTimeout(ctx, 3*time.Second)
					value, err := s.GetLatest(load, id)
					c()
					if err != nil {
						continue
					}
					g = value
				case *goredis.Message:
					var e struct {
						DriverID  string   `json:"driver_id"`
						VehicleID string   `json:"vehicle_id"`
						Latitude  *float64 `json:"latitude"`
						Longitude *float64 `json:"longitude"`
						Updated   int64    `json:"updated_at_ms"`
						Recorded  int64    `json:"recorded_at_ms"`
					}
					if len(m.Payload) > 4096 || json.Unmarshal([]byte(m.Payload), &e) != nil || e.DriverID != id || e.Latitude == nil || e.Longitude == nil {
						continue
					}
					g = domain.DriverGPS{DriverID: e.DriverID, VehicleID: e.VehicleID, Latitude: *e.Latitude, Longitude: *e.Longitude, UpdatedAt: time.UnixMilli(e.Updated).UTC(), RecordedAt: time.UnixMilli(e.Recorded).UTC()}
					if e.Updated <= 0 || e.Recorded <= 0 || !g.Valid() {
						continue
					}
				default:
					continue
				}
				if g.RecordedAt.After(time.Now().Add(5*time.Second)) || g.UpdatedAt.After(time.Now().Add(5*time.Second)) || !g.RecordedAt.After(last) {
					continue
				}
				last = g.RecordedAt
				select {
				case sub.out <- g:
				default:
					select {
					case <-sub.out:
					default:
					}
					select {
					case sub.out <- g:
					default:
					}
				}
			}
		}
	}()
	return sub, nil
}
