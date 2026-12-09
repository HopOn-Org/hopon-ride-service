ALTER TABLE ride_outbox_events DROP CONSTRAINT ride_outbox_events_status_check;
UPDATE ride_outbox_events SET status = 'PENDING' WHERE status = 'FAILED';
ALTER TABLE ride_outbox_events ADD CONSTRAINT ride_outbox_events_status_check
    CHECK (status IN ('PENDING', 'PROCESSING', 'DELIVERED', 'DEAD'));
ALTER TABLE ride_outbox_events ADD COLUMN lock_token UUID;
DROP INDEX idx_ride_outbox_pending;
CREATE INDEX idx_ride_outbox_pending ON ride_outbox_events(next_attempt_at, created_at) WHERE status = 'PENDING';
CREATE INDEX idx_ride_outbox_expired_leases ON ride_outbox_events(locked_until) WHERE status = 'PROCESSING';
CREATE INDEX idx_ride_outbox_dead ON ride_outbox_events(created_at) WHERE status = 'DEAD';
CREATE INDEX idx_rides_searching_timeout ON rides(requested_at) WHERE status = 'SEARCHING';
-- No dispatch backfill: pre-outbox rides require explicit reconciliation.
