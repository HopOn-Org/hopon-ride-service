CREATE EXTENSION IF NOT EXISTS pgcrypto;

CREATE TABLE pricing_rules (
                               id UUID PRIMARY KEY,
                               vehicle_type VARCHAR(30) NOT NULL,
                               version INTEGER NOT NULL CHECK (version > 0),

                               base_fare_cents BIGINT NOT NULL CHECK (base_fare_cents >= 0),
                               per_km_cents BIGINT NOT NULL CHECK (per_km_cents >= 0),
                               per_minute_cents BIGINT NOT NULL CHECK (per_minute_cents >= 0),
                               minimum_fare_cents BIGINT NOT NULL CHECK (minimum_fare_cents >= 0),

                               currency CHAR(3) NOT NULL DEFAULT 'LKR',
                               is_active BOOLEAN NOT NULL DEFAULT FALSE,
                               created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

                               UNIQUE (vehicle_type, version)
);

CREATE UNIQUE INDEX idx_active_pricing_vehicle
    ON pricing_rules(vehicle_type, currency)
    WHERE is_active = TRUE;

CREATE TABLE ride_quotes (
                             id UUID PRIMARY KEY,
                             passenger_id UUID NOT NULL,

                             pickup_lat DOUBLE PRECISION NOT NULL
                                 CHECK (pickup_lat BETWEEN -90 AND 90),
                             pickup_lng DOUBLE PRECISION NOT NULL
                                 CHECK (pickup_lng BETWEEN -180 AND 180),

                             dropoff_lat DOUBLE PRECISION NOT NULL
                                 CHECK (dropoff_lat BETWEEN -90 AND 90),
                             dropoff_lng DOUBLE PRECISION NOT NULL
                                 CHECK (dropoff_lng BETWEEN -180 AND 180),

                             distance_meters BIGINT NOT NULL CHECK (distance_meters > 0),
                             duration_seconds BIGINT NOT NULL CHECK (duration_seconds > 0),
                             encoded_polyline TEXT NOT NULL DEFAULT '',

                             currency CHAR(3) NOT NULL DEFAULT 'LKR',
                             created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
                             expires_at TIMESTAMPTZ NOT NULL,

                             CHECK (expires_at > created_at)
);

CREATE INDEX idx_quotes_passenger
    ON ride_quotes(passenger_id, created_at DESC);

CREATE TABLE ride_quote_fares (
                                  quote_id UUID NOT NULL
                                      REFERENCES ride_quotes(id) ON DELETE CASCADE,

                                  vehicle_type VARCHAR(30) NOT NULL,

                                  pricing_rule_id UUID NOT NULL
                                      REFERENCES pricing_rules(id),

                                  pricing_version INTEGER NOT NULL,
                                  estimated_fare_cents BIGINT NOT NULL
                                      CHECK (estimated_fare_cents >= 0),

                                  PRIMARY KEY (quote_id, vehicle_type)
);

CREATE TABLE rides (
                       id UUID PRIMARY KEY,

                       passenger_id UUID NOT NULL,
                       driver_id UUID,
                       vehicle_id UUID,

                       quote_id UUID NOT NULL UNIQUE
                           REFERENCES ride_quotes(id),

                       vehicle_type VARCHAR(30) NOT NULL,

                       pickup_lat DOUBLE PRECISION NOT NULL
                           CHECK (pickup_lat BETWEEN -90 AND 90),
                       pickup_lng DOUBLE PRECISION NOT NULL
                           CHECK (pickup_lng BETWEEN -180 AND 180),

                       dropoff_lat DOUBLE PRECISION NOT NULL
                           CHECK (dropoff_lat BETWEEN -90 AND 90),
                       dropoff_lng DOUBLE PRECISION NOT NULL
                           CHECK (dropoff_lng BETWEEN -180 AND 180),

                       estimated_distance_m BIGINT NOT NULL,
                       estimated_duration_s BIGINT NOT NULL,

                       estimated_fare_cents BIGINT NOT NULL
                           CHECK (estimated_fare_cents >= 0),

                       final_fare_cents BIGINT
                           CHECK (final_fare_cents >= 0),

                       currency CHAR(3) NOT NULL DEFAULT 'LKR',
                       payment_method VARCHAR(20) NOT NULL,

                       status VARCHAR(30) NOT NULL CHECK (
                           status IN (
                                      'REQUESTED',
                                      'SEARCHING',
                                      'DRIVER_ASSIGNED',
                                      'DRIVER_ARRIVED',
                                      'IN_PROGRESS',
                                      'COMPLETED',
                                      'CANCELLED',
                                      'NO_DRIVER_FOUND'
                               )
                           ),

                       requested_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
                       assigned_at TIMESTAMPTZ,
                       arrived_at TIMESTAMPTZ,
                       started_at TIMESTAMPTZ,
                       completed_at TIMESTAMPTZ,
                       cancelled_at TIMESTAMPTZ,

                       cancellation_reason TEXT,
                       version INTEGER NOT NULL DEFAULT 1
);

CREATE INDEX idx_rides_passenger
    ON rides(passenger_id, requested_at DESC);

CREATE INDEX idx_rides_driver
    ON rides(driver_id, requested_at DESC);

CREATE INDEX idx_rides_status
    ON rides(status);

CREATE UNIQUE INDEX idx_one_active_ride_per_passenger
    ON rides(passenger_id)
    WHERE status IN (
    'REQUESTED',
    'SEARCHING',
    'DRIVER_ASSIGNED',
    'DRIVER_ARRIVED',
    'IN_PROGRESS'
);

CREATE UNIQUE INDEX idx_one_active_ride_per_driver
    ON rides(driver_id)
    WHERE driver_id IS NOT NULL
AND status IN (
    'DRIVER_ASSIGNED',
    'DRIVER_ARRIVED',
    'IN_PROGRESS'
);

CREATE TABLE ride_status_history (
                                     id BIGSERIAL PRIMARY KEY,
                                     ride_id UUID NOT NULL REFERENCES rides(id),
                                     old_status VARCHAR(30),
                                     new_status VARCHAR(30) NOT NULL,
                                     actor_id VARCHAR(128) NOT NULL,
                                     changed_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_ride_history_ride
    ON ride_status_history(ride_id, changed_at DESC);

-- Example MVP pricing; replace with your actual tariffs.
INSERT INTO pricing_rules (
    id, vehicle_type, version,
    base_fare_cents, per_km_cents,
    per_minute_cents, minimum_fare_cents,
    currency, is_active
)
VALUES
    (gen_random_uuid(), 'TUK', 1, 15000, 6500, 500, 25000, 'LKR', TRUE),
    (gen_random_uuid(), 'MINI', 1, 25000, 9500, 700, 40000, 'LKR', TRUE),
    (gen_random_uuid(), 'CAR', 1, 35000, 12000, 900, 55000, 'LKR', TRUE),
    (gen_random_uuid(), 'VAN', 1, 50000, 16000, 1200, 80000, 'LKR', TRUE);