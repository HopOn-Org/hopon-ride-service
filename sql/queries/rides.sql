-- name: GetRideByID :one
SELECT *
FROM rides
WHERE id = $1;

-- name: ListPassengerRides :many
SELECT *
FROM rides
WHERE passenger_id = $1
ORDER BY requested_at DESC
    LIMIT $2;

-- name: ListDriverRides :many
SELECT *
FROM rides
WHERE driver_id = $1
ORDER BY requested_at DESC
    LIMIT $2;

-- name: GetRideByQuoteID :one
SELECT *
FROM rides
WHERE quote_id = $1;