-- name: GetQuoteByID :one
SELECT *
FROM ride_quotes
WHERE id = $1;

-- name: GetQuoteFares :many
SELECT *
FROM ride_quote_fares
WHERE quote_id = $1
ORDER BY vehicle_type;