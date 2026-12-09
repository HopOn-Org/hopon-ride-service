package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"hopon-ride-service/internal/domain"
)

type RideRepository struct {
	DB            *pgxpool.Pool
	SearchTimeout time.Duration
}

func NewRideRepository(db *pgxpool.Pool) *RideRepository {
	return &RideRepository{DB: db, SearchTimeout: 90 * time.Second}
}

const rideColumns = `
	id, passenger_id, driver_id, vehicle_id,
	quote_id, vehicle_type,
	pickup_lat, pickup_lng,
	dropoff_lat, dropoff_lng,
	estimated_distance_m, estimated_duration_s,
	estimated_fare_cents, final_fare_cents,
	currency, payment_method, status,
	requested_at, assigned_at, arrived_at,
	started_at, completed_at, cancelled_at,
	cancellation_reason, version
`

func scanRide(row pgx.Row) (domain.Ride, error) {
	var ride domain.Ride
	var finalFare *int64

	err := row.Scan(
		&ride.ID,
		&ride.PassengerID,
		&ride.DriverID,
		&ride.VehicleID,
		&ride.QuoteID,
		&ride.VehicleType,
		&ride.Pickup.Latitude,
		&ride.Pickup.Longitude,
		&ride.Dropoff.Latitude,
		&ride.Dropoff.Longitude,
		&ride.EstimatedDistanceM,
		&ride.EstimatedDurationS,
		&ride.EstimatedFare.Cents,
		&finalFare,
		&ride.Currency,
		&ride.PaymentMethod,
		&ride.Status,
		&ride.RequestedAt,
		&ride.AssignedAt,
		&ride.ArrivedAt,
		&ride.StartedAt,
		&ride.CompletedAt,
		&ride.CancelledAt,
		&ride.CancellationReason,
		&ride.Version,
	)

	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Ride{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.Ride{}, err
	}

	if finalFare != nil {
		ride.FinalFare = &domain.Money{
			Cents: *finalFare,
		}
	}

	return ride, nil
}

func (r *RideRepository) CreateWithDispatch(
	ctx context.Context,
	ride domain.Ride,
	event domain.OutboxEvent,
) error {
	if err := validateDispatchEvent(ride, event); err != nil {
		return err
	}
	tx, err := r.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	// A quote may only be consumed once, and must still
	// belong to this passenger and be unexpired.
	tag, err := tx.Exec(ctx, `
		INSERT INTO rides (
			id, passenger_id, quote_id, vehicle_type,
			pickup_lat, pickup_lng,
			dropoff_lat, dropoff_lng,
			estimated_distance_m, estimated_duration_s,
			estimated_fare_cents, currency,
			payment_method, status, requested_at, version
		)
		SELECT
			$1, q.passenger_id, q.id, f.vehicle_type,
			q.pickup_lat, q.pickup_lng,
			q.dropoff_lat, q.dropoff_lng,
			q.distance_meters, q.duration_seconds,
			f.estimated_fare_cents, q.currency,
			$4, $5, $6, 1
		FROM ride_quotes q
		JOIN ride_quote_fares f ON f.quote_id = q.id
		WHERE q.id = $2
		  AND q.passenger_id = $3
		  AND f.vehicle_type = $7
		  AND q.expires_at > NOW()
	`,
		ride.ID,
		ride.QuoteID,
		ride.PassengerID,
		string(ride.PaymentMethod),
		string(ride.Status),
		ride.RequestedAt,
		ride.VehicleType,
	)
	if err != nil {
		return mapRideDBError(err)
	}

	if tag.RowsAffected() != 1 {
		return domain.ErrQuoteExpired
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO ride_status_history (
			ride_id, old_status, new_status, actor_id
		) VALUES ($1, NULL, $2, $3)
	`, ride.ID, string(ride.Status), ride.PassengerID)
	if err != nil {
		return err
	}

	if err := insertOutboxEvent(ctx, tx, event); err != nil {
		return fmt.Errorf("insert ride dispatch event: %w", err)
	}
	return tx.Commit(ctx)
}

func mapRideDBError(err error) error {
	var pgErr *pgconn.PgError

	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		switch pgErr.ConstraintName {
		case "idx_one_active_ride_per_passenger",
			"idx_one_active_ride_per_driver":
			return domain.ErrActiveRideExists
		default:
			return domain.ErrQuoteUsed
		}
	}

	return err
}

func (r *RideRepository) GetByID(
	ctx context.Context,
	id string,
) (domain.Ride, error) {
	return scanRide(r.DB.QueryRow(
		ctx,
		"SELECT "+rideColumns+" FROM rides WHERE id = $1",
		id,
	))
}

func (r *RideRepository) GetByQuoteID(
	ctx context.Context,
	quoteID string,
) (domain.Ride, error) {
	return scanRide(r.DB.QueryRow(
		ctx,
		"SELECT "+rideColumns+" FROM rides WHERE quote_id = $1",
		quoteID,
	))
}

func (r *RideRepository) ListByPassenger(
	ctx context.Context,
	passengerID string,
	limit int,
) ([]domain.Ride, error) {
	return r.list(ctx, `
		SELECT `+rideColumns+`
		FROM rides
		WHERE passenger_id = $1
		ORDER BY requested_at DESC
		LIMIT $2
	`, passengerID, limit)
}

func (r *RideRepository) ListByDriver(
	ctx context.Context,
	driverID string,
	limit int,
) ([]domain.Ride, error) {
	return r.list(ctx, `
		SELECT `+rideColumns+`
		FROM rides
		WHERE driver_id = $1
		ORDER BY requested_at DESC
		LIMIT $2
	`, driverID, limit)
}

func (r *RideRepository) list(
	ctx context.Context,
	query string,
	args ...any,
) ([]domain.Ride, error) {
	rows, err := r.DB.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := make([]domain.Ride, 0)

	for rows.Next() {
		ride, err := scanRide(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, ride)
	}

	return result, rows.Err()
}

func (r *RideRepository) GetActiveByDriver(
	ctx context.Context,
	driverID string,
) (domain.Ride, error) {
	return scanRide(r.DB.QueryRow(ctx, `
		SELECT `+rideColumns+`
		FROM rides
		WHERE driver_id = $1
		AND status IN (
			'DRIVER_ASSIGNED',
			'DRIVER_ARRIVED',
			'IN_PROGRESS'
		)
		LIMIT 1
	`, driverID))
}

func (r *RideRepository) AssignDriver(
	ctx context.Context,
	rideID string,
	driverID string,
	vehicleID string,
) (domain.Ride, error) {
	tx, err := r.DB.Begin(ctx)
	if err != nil {
		return domain.Ride{}, err
	}
	defer tx.Rollback(ctx)

	tag, err := tx.Exec(ctx, `
		UPDATE rides
		SET
			driver_id = $2,
			vehicle_id = $3,
			status = 'DRIVER_ASSIGNED',
			assigned_at = NOW(),
			version = version + 1
		WHERE id = $1
		  AND status = 'SEARCHING'
		  AND driver_id IS NULL
		  AND requested_at > NOW() - ($4::bigint * INTERVAL '1 millisecond')
	`, rideID, driverID, vehicleID, r.SearchTimeout.Milliseconds())
	if err != nil {
		return domain.Ride{}, mapRideDBError(err)
	}

	if tag.RowsAffected() != 1 {
		return domain.Ride{}, domain.ErrConflict
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO ride_status_history (
			ride_id, old_status, new_status, actor_id
		)
		VALUES (
			$1, 'SEARCHING', 'DRIVER_ASSIGNED', $2
		)
	`, rideID, "matching-service")
	if err != nil {
		return domain.Ride{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return domain.Ride{}, err
	}

	return r.GetByID(ctx, rideID)
}

func (r *RideRepository) Transition(
	ctx context.Context,
	rideID string,
	expected domain.RideStatus,
	next domain.RideStatus,
	actorID string,
	reason *string,
	finalFare *domain.Money,
) (domain.Ride, error) {
	if !expected.CanTransitionTo(next) {
		return domain.Ride{}, domain.ErrInvalidTransition
	}

	tx, err := r.DB.Begin(ctx)
	if err != nil {
		return domain.Ride{}, fmt.Errorf("begin ride transition: %w", err)
	}
	defer tx.Rollback(ctx)

	var finalCents any
	if finalFare != nil {
		finalCents = finalFare.Cents
	}

	tag, err := tx.Exec(ctx, `
		UPDATE rides
		SET
			status = $3::varchar,
			version = version + 1,
			arrived_at = CASE
				WHEN $3::varchar = 'DRIVER_ARRIVED'
				THEN NOW() ELSE arrived_at END,
			started_at = CASE
				WHEN $3::varchar = 'IN_PROGRESS'
				THEN NOW() ELSE started_at END,
			completed_at = CASE
				WHEN $3::varchar = 'COMPLETED'
				THEN NOW() ELSE completed_at END,
			cancelled_at = CASE
				WHEN $3::varchar = 'CANCELLED'
				THEN NOW() ELSE cancelled_at END,
			cancellation_reason = COALESCE(
				$4, cancellation_reason
			),
			final_fare_cents = COALESCE(
				$5, final_fare_cents
			)
		WHERE id = $1 AND status = $2
	`,
		rideID,
		string(expected),
		string(next),
		reason,
		finalCents,
	)
	if err != nil {
		return domain.Ride{}, fmt.Errorf("update ride status: %w", err)
	}

	if tag.RowsAffected() != 1 {
		return domain.Ride{}, domain.ErrConflict
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO ride_status_history (
			ride_id, old_status, new_status, actor_id
		)
		VALUES ($1,$2,$3,$4)
	`, rideID, string(expected), string(next), actorID)
	if err != nil {
		return domain.Ride{}, fmt.Errorf("insert ride status history: %w", err)
	}

	if next == domain.RideCancelled || next == domain.RideNoDriverFound {
		payload, err := json.Marshal(map[string]string{"ride_id": rideID, "reason": string(next)})
		if err != nil {
			return domain.Ride{}, err
		}
		_, err = tx.Exec(ctx, `INSERT INTO ride_outbox_events (id,ride_id,event_type,payload)
		VALUES ($1,$2,$3,$4) ON CONFLICT (ride_id,event_type) DO NOTHING`, uuid.NewString(), rideID, domain.RideDispatchCancelled, payload)
		if err != nil {
			return domain.Ride{}, fmt.Errorf("queue matching cancellation: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.Ride{}, fmt.Errorf("commit ride transition: %w", err)
	}

	ride, err := r.GetByID(ctx, rideID)
	if err != nil {
		return domain.Ride{}, fmt.Errorf("read ride after committed transition: %w", err)
	}
	return ride, nil
}

var _ = time.Time{}
