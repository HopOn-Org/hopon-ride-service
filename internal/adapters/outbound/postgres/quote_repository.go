package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hopon-ride-service/internal/domain"
)

type QuoteRepository struct {
	DB *pgxpool.Pool
}

func NewQuoteRepository(db *pgxpool.Pool) *QuoteRepository {
	return &QuoteRepository{DB: db}
}

func (r *QuoteRepository) Create(
	ctx context.Context,
	quote domain.Quote,
) error {
	tx, err := r.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	_, err = tx.Exec(ctx, `
		INSERT INTO ride_quotes (
			id, passenger_id,
			pickup_lat, pickup_lng,
			dropoff_lat, dropoff_lng,
			distance_meters, duration_seconds,
			encoded_polyline, currency,
			created_at, expires_at
		)
		VALUES (
			$1,$2,$3,$4,$5,$6,
			$7,$8,$9,$10,$11,$12
		)
	`,
		quote.ID,
		quote.PassengerID,
		quote.Pickup.Latitude,
		quote.Pickup.Longitude,
		quote.Dropoff.Latitude,
		quote.Dropoff.Longitude,
		quote.Route.DistanceMeters,
		quote.Route.DurationSeconds,
		quote.Route.EncodedPolyline,
		quote.Currency,
		quote.CreatedAt,
		quote.ExpiresAt,
	)
	if err != nil {
		return err
	}

	for _, fare := range quote.Fares {
		_, err = tx.Exec(ctx, `
			INSERT INTO ride_quote_fares (
				quote_id, vehicle_type,
				pricing_rule_id, pricing_version,
				estimated_fare_cents
			)
			VALUES ($1,$2,$3,$4,$5)
		`,
			quote.ID,
			fare.VehicleType,
			fare.PricingRuleID,
			fare.PricingVersion,
			fare.EstimatedFare.Cents,
		)
		if err != nil {
			return err
		}
	}

	return tx.Commit(ctx)
}

func (r *QuoteRepository) GetByID(
	ctx context.Context,
	id string,
) (domain.Quote, error) {
	var q domain.Quote

	err := r.DB.QueryRow(ctx, `
		SELECT
			id, passenger_id,
			pickup_lat, pickup_lng,
			dropoff_lat, dropoff_lng,
			distance_meters, duration_seconds,
			encoded_polyline, currency,
			created_at, expires_at
		FROM ride_quotes
		WHERE id = $1
	`, id).Scan(
		&q.ID,
		&q.PassengerID,
		&q.Pickup.Latitude,
		&q.Pickup.Longitude,
		&q.Dropoff.Latitude,
		&q.Dropoff.Longitude,
		&q.Route.DistanceMeters,
		&q.Route.DurationSeconds,
		&q.Route.EncodedPolyline,
		&q.Currency,
		&q.CreatedAt,
		&q.ExpiresAt,
	)

	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Quote{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.Quote{}, err
	}

	rows, err := r.DB.Query(ctx, `
		SELECT
			vehicle_type,
			pricing_rule_id,
			pricing_version,
			estimated_fare_cents
		FROM ride_quote_fares
		WHERE quote_id = $1
		ORDER BY vehicle_type
	`, id)
	if err != nil {
		return domain.Quote{}, err
	}
	defer rows.Close()

	q.Fares = make([]domain.QuoteFare, 0)

	for rows.Next() {
		var fare domain.QuoteFare

		err := rows.Scan(
			&fare.VehicleType,
			&fare.PricingRuleID,
			&fare.PricingVersion,
			&fare.EstimatedFare.Cents,
		)
		if err != nil {
			return domain.Quote{}, err
		}

		q.Fares = append(q.Fares, fare)
	}

	if err := rows.Err(); err != nil {
		return domain.Quote{}, err
	}

	return q, nil
}
