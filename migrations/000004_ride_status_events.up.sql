CREATE TABLE ride_status_outbox (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    ride_id UUID NOT NULL REFERENCES rides(id) ON DELETE CASCADE,
    ride_version INTEGER NOT NULL CHECK (ride_version > 0),
    previous_status VARCHAR(30),
    ride_status VARCHAR(30) NOT NULL,
    delivery_status VARCHAR(20) NOT NULL DEFAULT 'PENDING'
        CHECK (delivery_status IN ('PENDING', 'PROCESSING', 'DELIVERED')),
    attempts INTEGER NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    lock_token UUID,
    locked_until TIMESTAMPTZ,
    last_error TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    delivered_at TIMESTAMPTZ,
    UNIQUE (ride_id, ride_version)
);
CREATE INDEX idx_ride_status_outbox_pending
    ON ride_status_outbox(next_attempt_at, created_at) WHERE delivery_status = 'PENDING';
CREATE INDEX idx_ride_status_outbox_processing
    ON ride_status_outbox(locked_until) WHERE delivery_status = 'PROCESSING';

CREATE FUNCTION enqueue_ride_status_event() RETURNS TRIGGER LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        INSERT INTO ride_status_outbox (ride_id, ride_version, previous_status, ride_status)
        VALUES (NEW.id, NEW.version, NULL, NEW.status);
    ELSIF OLD.status IS DISTINCT FROM NEW.status THEN
        IF NEW.version <= OLD.version THEN
            RAISE EXCEPTION 'Ride version must increase on status change';
        END IF;
        INSERT INTO ride_status_outbox (ride_id, ride_version, previous_status, ride_status)
        VALUES (NEW.id, NEW.version, OLD.status, NEW.status);
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER trg_ride_status_outbox AFTER INSERT OR UPDATE OF status ON rides
    FOR EACH ROW EXECUTE FUNCTION enqueue_ride_status_event();
-- Existing rides synchronize through PostgreSQL snapshots; no notification backfill.
