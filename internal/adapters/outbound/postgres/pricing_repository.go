package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hopon-ride-service/internal/domain"
)

type PricingRepository struct {
	DB *pgxpool.Pool
}

func NewPricingRepository(db *pgxpool.Pool) *PricingRepository {
	return &PricingRepository{DB: db}
}

const pricingColumns = `
	id, vehicle_type, version,
	base_fare_cents, per_km_cents,
	per_minute_cents, minimum_fare_cents,
	currency, is_active, created_at
`

func (r *PricingRepository) ListActive(
	ctx context.Context,
) ([]domain.PricingRule, error) {
	return r.list(ctx, true)
}

func (r *PricingRepository) ListAll(
	ctx context.Context,
) ([]domain.PricingRule, error) {
	return r.list(ctx, false)
}

func (r *PricingRepository) list(
	ctx context.Context,
	activeOnly bool,
) ([]domain.PricingRule, error) {
	query := "SELECT " + pricingColumns +
		" FROM pricing_rules"

	if activeOnly {
		query += " WHERE is_active = TRUE"
	}

	query += " ORDER BY vehicle_type, version DESC"

	rows, err := r.DB.Query(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := make([]domain.PricingRule, 0)

	for rows.Next() {
		var rule domain.PricingRule

		err := rows.Scan(
			&rule.ID,
			&rule.VehicleType,
			&rule.Version,
			&rule.BaseFare.Cents,
			&rule.PerKmRate.Cents,
			&rule.PerMinuteRate.Cents,
			&rule.MinimumFare.Cents,
			&rule.Currency,
			&rule.Active,
			&rule.CreatedAt,
		)
		if err != nil {
			return nil, err
		}

		result = append(result, rule)
	}

	return result, rows.Err()
}

func (r *PricingRepository) Create(
	ctx context.Context,
	rule domain.PricingRule,
) error {
	tx, err := r.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	// Serialize version generation per vehicle type.
	_, err = tx.Exec(ctx, `
		SELECT pg_advisory_xact_lock(
			hashtext($1)
		)
	`, rule.VehicleType)
	if err != nil {
		return err
	}

	err = tx.QueryRow(ctx, `
		SELECT COALESCE(MAX(version), 0) + 1
		FROM pricing_rules
		WHERE vehicle_type = $1
	`, rule.VehicleType).Scan(&rule.Version)
	if err != nil {
		return err
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO pricing_rules (
			id, vehicle_type, version,
			base_fare_cents, per_km_cents,
			per_minute_cents, minimum_fare_cents,
			currency, is_active, created_at
		)
		VALUES (
			$1,$2,$3,$4,$5,$6,$7,$8,FALSE,$9
		)
	`,
		rule.ID,
		rule.VehicleType,
		rule.Version,
		rule.BaseFare.Cents,
		rule.PerKmRate.Cents,
		rule.PerMinuteRate.Cents,
		rule.MinimumFare.Cents,
		rule.Currency,
		rule.CreatedAt,
	)
	if err != nil {
		return err
	}

	return tx.Commit(ctx)
}

func (r *PricingRepository) Activate(
	ctx context.Context,
	ruleID string,
) error {
	tx, err := r.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var vehicleType, currency string

	err = tx.QueryRow(ctx, `
		SELECT vehicle_type, currency
		FROM pricing_rules
		WHERE id = $1
	`, ruleID).Scan(&vehicleType, &currency)

	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrNotFound
	}
	if err != nil {
		return err
	}

	_, err = tx.Exec(ctx, `
		SELECT pg_advisory_xact_lock(hashtext($1))
	`, vehicleType)
	if err != nil {
		return err
	}

	_, err = tx.Exec(ctx, `
		UPDATE pricing_rules
		SET is_active = FALSE
		WHERE vehicle_type = $1 AND currency = $2
	`, vehicleType, currency)
	if err != nil {
		return err
	}

	_, err = tx.Exec(ctx, `
		UPDATE pricing_rules
		SET is_active = TRUE
		WHERE id = $1
	`, ruleID)
	if err != nil {
		return err
	}

	return tx.Commit(ctx)
}
