package usecase

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"hopon-ride-service/internal/application/ports"
	"hopon-ride-service/internal/domain"
	"testing"
	"time"
)

type bookingRepository struct {
	ports.RideRepository
	ride  domain.Ride
	event domain.OutboxEvent
	err   error
}

func (r *bookingRepository) GetByQuoteID(context.Context, string) (domain.Ride, error) {
	return domain.Ride{}, domain.ErrNotFound
}

func (r *bookingRepository) CreateWithDispatch(_ context.Context, ride domain.Ride, event domain.OutboxEvent) error {
	r.ride, r.event = ride, event
	return r.err
}

type bookingQuotes struct {
	ports.QuoteRepository
	quote domain.Quote
}

func (q bookingQuotes) GetByID(context.Context, string) (domain.Quote, error) { return q.quote, nil }

type forbiddenMatching struct{ t *testing.T }

func (m forbiddenMatching) RequestMatch(context.Context, ports.MatchRequest) error {
	m.t.Fatal("booking must not call matching")
	return nil
}
func TestCreateRidePersistsDispatchWithoutMatching(t *testing.T) {
	for _, saveErr := range []error{nil, errors.New("database unavailable")} {
		repo := &bookingRepository{err: saveErr}
		quote := domain.Quote{ID: uuid.NewString(), PassengerID: uuid.NewString(), Pickup: domain.GeoPoint{Latitude: 6.9, Longitude: 79.8}, Dropoff: domain.GeoPoint{Latitude: 6.8, Longitude: 79.9}, Currency: "LKR", ExpiresAt: time.Now().Add(time.Hour), Fares: []domain.QuoteFare{{VehicleType: "MINI"}}}
		service := &Service{Rides: repo, Quotes: bookingQuotes{quote: quote}, Matching: forbiddenMatching{t}}
		ride, err := service.CreateRide(context.Background(), quote.PassengerID, quote.ID, " mini ", domain.PaymentCash)
		if !errors.Is(err, saveErr) {
			t.Fatalf("got %v, want %v", err, saveErr)
		}
		if saveErr != nil {
			if ride.ID != "" {
				t.Fatal("returned ride on failed save")
			}
			continue
		}
		event := repo.event
		var payload domain.DispatchPayload
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			t.Fatal(err)
		}
		if ride.Status != domain.RideSearching || event.ID == "" || event.RideID != ride.ID || event.EventType != domain.RideDispatchRequested || event.Status != domain.OutboxPending || event.Attempts != 0 || !event.CreatedAt.Equal(ride.RequestedAt) || !event.NextAttemptAt.Equal(ride.RequestedAt) {
			t.Fatalf("invalid event: %+v", event)
		}
		if payload.RideID != ride.ID || payload.VehicleType != "MINI" || payload.Pickup != quote.Pickup || payload.Dropoff != quote.Dropoff {
			t.Fatalf("invalid payload: %+v", payload)
		}
	}
}
