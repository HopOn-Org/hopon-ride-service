package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"hopon-ride-service/internal/application/ports"
	"hopon-ride-service/internal/domain"
)

// Validate before opening a transaction so a mismatched event cannot commit.
func validateDispatchEvent(ride domain.Ride, event domain.OutboxEvent) error {
	var payload domain.DispatchPayload
	if event.ID == "" || event.RideID != ride.ID ||
		event.EventType != domain.RideDispatchRequested ||
		event.Status != domain.OutboxPending || event.Attempts != 0 ||
		event.CreatedAt.IsZero() || event.NextAttemptAt.IsZero() ||
		event.LockedUntil != nil || event.LockToken != "" || event.DeliveredAt != nil || event.LastError != nil ||
		ride.Status != domain.RideSearching ||
		json.Unmarshal(event.Payload, &payload) != nil ||
		payload.RideID != ride.ID || payload.VehicleType != ride.VehicleType ||
		!payload.Pickup.Equal(ride.Pickup) || !payload.Dropoff.Equal(ride.Dropoff) {
		return fmt.Errorf("invalid ride dispatch event: %w", domain.ErrInvalidInput)
	}
	return nil
}

type OutboxRepository struct{ DB *pgxpool.Pool }

func NewOutboxRepository(db *pgxpool.Pool) *OutboxRepository { return &OutboxRepository{DB: db} }

var _ ports.OutboxRepository = (*OutboxRepository)(nil)

func (r *OutboxRepository) ClaimPending(ctx context.Context, limit int, lease time.Duration) ([]domain.OutboxEvent, error) {
	if limit < 1 || lease < time.Second {
		return nil, domain.ErrInvalidInput
	}
	rows, err := r.DB.Query(ctx, `
 WITH candidates AS (
 SELECT id FROM ride_outbox_events
 WHERE (status='PENDING' AND next_attempt_at <= NOW())
 OR (status='PROCESSING' AND (locked_until IS NULL OR locked_until <= NOW()))
 ORDER BY next_attempt_at, created_at FOR UPDATE SKIP LOCKED LIMIT $1
 )
 UPDATE ride_outbox_events o SET status='PROCESSING', lock_token=gen_random_uuid(),
 locked_until=NOW()+($2::bigint * INTERVAL '1 millisecond'), attempts=attempts+1
 FROM candidates c WHERE o.id=c.id
 RETURNING o.id,o.ride_id,o.event_type,o.payload,o.status,o.attempts,o.next_attempt_at,
 o.lock_token,o.locked_until,o.last_error,o.created_at,o.delivered_at`, limit, lease.Milliseconds())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := make([]domain.OutboxEvent, 0)
	for rows.Next() {
		var e domain.OutboxEvent
		if err := rows.Scan(&e.ID, &e.RideID, &e.EventType, &e.Payload, &e.Status, &e.Attempts, &e.NextAttemptAt, &e.LockToken, &e.LockedUntil, &e.LastError, &e.CreatedAt, &e.DeliveredAt); err != nil {
			return nil, err
		}
		events = append(events, e)
	}
	return events, rows.Err()
}

func (r *OutboxRepository) save(ctx context.Context, id, token, status string, next time.Time, message string) error {
	tag, err := r.DB.Exec(ctx, `UPDATE ride_outbox_events SET status=$3::varchar,
	 next_attempt_at=CASE WHEN $3::varchar='PENDING' THEN $4 ELSE next_attempt_at END,
	 last_error=NULLIF($5,''), delivered_at=CASE WHEN $3::varchar='DELIVERED' THEN NOW() ELSE NULL END,
 lock_token=NULL,locked_until=NULL
 WHERE id=$1 AND lock_token=$2 AND status='PROCESSING' AND locked_until>NOW()`, id, token, status, next, message)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return domain.ErrConflict
	}
	return nil
}
func (r *OutboxRepository) MarkDelivered(ctx context.Context, id, token string) error {
	return r.save(ctx, id, token, "DELIVERED", time.Now(), "")
}
func (r *OutboxRepository) Retry(ctx context.Context, id, token string, next time.Time, message string) error {
	return r.save(ctx, id, token, "PENDING", next, message)
}
func (r *OutboxRepository) MarkDead(ctx context.Context, id, token, message string) error {
	return r.save(ctx, id, token, "DEAD", time.Now(), message)
}
func (r *OutboxRepository) RequeueDead(ctx context.Context, id string) error {
	tag, err := r.DB.Exec(ctx, `UPDATE ride_outbox_events SET status='PENDING',attempts=0,next_attempt_at=NOW(),last_error=NULL,lock_token=NULL,locked_until=NULL WHERE id=$1 AND status='DEAD'`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return domain.ErrNotFound
	}
	return nil
}
func (r *OutboxRepository) ListExpiredSearchingRides(ctx context.Context, before time.Time, limit int) ([]string, error) {
	if limit < 1 {
		return nil, domain.ErrInvalidInput
	}
	rows, err := r.DB.Query(ctx, `SELECT id FROM rides WHERE status='SEARCHING' AND requested_at <= $1 ORDER BY requested_at LIMIT $2`, before, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := make([]string, 0)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// The caller owns the transaction; never insert through a separate pool connection.
func insertOutboxEvent(ctx context.Context, tx pgx.Tx, event domain.OutboxEvent) error {
	_, err := tx.Exec(ctx, `
        INSERT INTO ride_outbox_events
            (id, ride_id, event_type, payload, status, next_attempt_at, created_at)
        VALUES ($1, $2, $3, $4, $5, $6, $7)
    `, event.ID, event.RideID, event.EventType, event.Payload,
		event.Status, event.NextAttemptAt, event.CreatedAt)
	return err
}
