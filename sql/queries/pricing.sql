-- name: ListActivePricingRules :many
SELECT *
FROM pricing_rules
WHERE is_active = TRUE
ORDER BY vehicle_type;

-- name: ListAllPricingRules :many
SELECT *
FROM pricing_rules
ORDER BY vehicle_type, version DESC;