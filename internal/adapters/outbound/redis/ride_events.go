package redis

import (
	"context"
	"encoding/json"
	"github.com/google/uuid"
	goredis "github.com/redis/go-redis/v9"
	"hopon-ride-service/internal/application/ports"
	"hopon-ride-service/internal/domain"
	"sync"
	"time"
)

type RideEventBus struct{ Client *goredis.Client }

func NewRideEventBus(c *goredis.Client) *RideEventBus { return &RideEventBus{Client: c} }
func RideChannel(id string) string                    { return "hopon:ride:" + id + ":events" }

var _ ports.RideEventPublisher = (*RideEventBus)(nil)
var _ ports.RideEventSubscriber = (*RideEventBus)(nil)

func (b *RideEventBus) PublishRideEvent(ctx context.Context, event domain.RideStatusMessage) error {
	id, err := uuid.Parse(event.RideID)
	if err != nil || id == uuid.Nil || event.Version < 1 || event.Type != "ride.status.changed" {
		return domain.ErrInvalidInput
	}
	event.RideID = id.String()
	payload, err := json.Marshal(event)
	if err != nil {
		return err
	}
	return b.Client.Publish(ctx, RideChannel(event.RideID), payload).Err()
}

type rideSubscription struct {
	pubsub   *goredis.PubSub
	events   chan domain.RideStatusMessage
	cancel   context.CancelFunc
	done     chan struct{}
	once     sync.Once
	closeErr error
}

func (s *rideSubscription) Events() <-chan domain.RideStatusMessage { return s.events }
func (s *rideSubscription) Close() error {
	s.once.Do(func() { s.cancel(); s.closeErr = s.pubsub.Close(); <-s.done })
	return s.closeErr
}
func (b *RideEventBus) SubscribeRideEvents(ctx context.Context, rideID string) (ports.RideEventSubscription, error) {
	id, err := uuid.Parse(rideID)
	if err != nil || id == uuid.Nil {
		return nil, domain.ErrInvalidInput
	}
	rideID = id.String()
	subCtx, cancel := context.WithCancel(ctx)
	pubsub := b.Client.Subscribe(subCtx, RideChannel(rideID))
	confirmCtx, confirmCancel := context.WithTimeout(subCtx, 5*time.Second)
	_, err = pubsub.Receive(confirmCtx)
	confirmCancel()
	if err != nil {
		cancel()
		pubsub.Close()
		return nil, err
	}
	s := &rideSubscription{pubsub: pubsub, events: make(chan domain.RideStatusMessage, 16), cancel: cancel, done: make(chan struct{})}
	incoming := pubsub.ChannelWithSubscriptions(goredis.WithChannelSize(64))
	go func() {
		defer close(s.done)
		defer close(s.events)
		for {
			select {
			case <-subCtx.Done():
				return
			case incomingEvent, ok := <-incoming:
				if !ok {
					return
				}
				var event domain.RideStatusMessage
				switch value := incomingEvent.(type) {
				case *goredis.Subscription:
					// Redis resubscribes after reconnect; recover anything missed in the gap.
					if value.Kind != "subscribe" {
						continue
					}
					event = domain.RideStatusMessage{Type: "ride.resync", RideID: rideID}
				case *goredis.Message:
					if len(value.Payload) > 16384 || json.Unmarshal([]byte(value.Payload), &event) != nil || event.RideID != rideID || event.Type != "ride.status.changed" || event.Version < 1 {
						continue
					}
				default:
					continue
				}
				select {
				case s.events <- event:
				case <-subCtx.Done():
					return
				}
			}
		}
	}()
	return s, nil
}
