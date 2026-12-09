package postgres

import (
	"context"
	"github.com/jackc/pgx/v5/pgxpool"
	"hopon-ride-service/internal/application/ports"
	"hopon-ride-service/internal/domain"
	"time"
)

type RideEventRepository struct{ DB *pgxpool.Pool }

func NewRideEventRepository(db *pgxpool.Pool) *RideEventRepository {
	return &RideEventRepository{DB: db}
}

var _ ports.RideEventRepository = (*RideEventRepository)(nil)

func (r *RideEventRepository) ClaimPending(ctx context.Context, limit int, lease time.Duration) ([]domain.RideStatusEvent, error) {
	if limit < 1 || lease < time.Second {
		return nil, domain.ErrInvalidInput
	}
	rows, err := r.DB.Query(ctx, `
 WITH candidates AS (
   SELECT id FROM ride_status_outbox
   WHERE (delivery_status='PENDING' AND next_attempt_at<=NOW())
      OR (delivery_status='PROCESSING' AND (locked_until IS NULL OR locked_until<=NOW()))
   ORDER BY next_attempt_at,created_at,id FOR UPDATE SKIP LOCKED LIMIT $1
 )
 UPDATE ride_status_outbox e SET delivery_status='PROCESSING',lock_token=gen_random_uuid(),
   locked_until=NOW()+($2::bigint * INTERVAL '1 millisecond'),attempts=attempts+1
 FROM candidates c WHERE e.id=c.id
 RETURNING e.id,e.ride_id,e.ride_version,e.previous_status,e.ride_status,e.delivery_status,
   e.attempts,e.lock_token,e.next_attempt_at,e.created_at`, limit, lease.Milliseconds())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := make([]domain.RideStatusEvent, 0)
	for rows.Next() {
		var e domain.RideStatusEvent
		if err := rows.Scan(&e.ID, &e.RideID, &e.RideVersion, &e.PreviousStatus, &e.Status, &e.DeliveryStatus, &e.Attempts, &e.LockToken, &e.NextAttemptAt, &e.CreatedAt); err != nil {
			return nil, err
		}
		events = append(events, e)
	}
	return events, rows.Err()
}
func (r *RideEventRepository) MarkDelivered(ctx context.Context, id, token string) error {
	tag, err := r.DB.Exec(ctx, `UPDATE ride_status_outbox SET delivery_status='DELIVERED',delivered_at=NOW(),lock_token=NULL,locked_until=NULL,last_error=NULL
 WHERE id=$1 AND lock_token=$2 AND delivery_status='PROCESSING' AND locked_until>NOW()`, id, token)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return domain.ErrConflict
	}
	return nil
}
func (r *RideEventRepository) Retry(ctx context.Context, id, token string, next time.Time, message string) error {
	tag, err := r.DB.Exec(ctx, `UPDATE ride_status_outbox SET delivery_status='PENDING',next_attempt_at=$3,last_error=$4,lock_token=NULL,locked_until=NULL
 WHERE id=$1 AND lock_token=$2 AND delivery_status='PROCESSING' AND locked_until>NOW()`, id, token, next, message)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return domain.ErrConflict
	}
	return nil
}
