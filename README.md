

## Step 10.7 ? Matching Service orchestration

The existing `/assign` and `/no-driver` callbacks are idempotent for the same
persisted outcome; cancelled or differently assigned rides still reject them.
`GET /internal/v1/rides/{rideId}/dispatch-state` uses the same MATCHING_SERVICE
JWT protection and returns status plus driver/vehicle IDs for reconciliation.

When `MATCHING_SERVICE_URL` is configured, the API now uses an auto-refreshing
Keycloak client-credentials adapter. Configure `KEYCLOAK_TOKEN_URL`,
`RIDE_SERVICE_CLIENT_ID`, and `RIDE_SERVICE_CLIENT_SECRET` through deployment
configuration/Secret Manager. The old static `MATCHING_SERVICE_TOKEN` is no
longer used by API bootstrap. The service account must have the Location API
audience and RIDE_SERVICE role; Matching pins the configured Ride Service client
in the token's `azp` claim. HTTPS is required except localhost development URLs.

Passenger cancellation is committed before Matching Service is notified at
`POST /internal/v1/matches/{rideId}/cancel`. Notification failures do not undo a
committed cancellation. Repeated cancellation requests retry notification, while
Matching independently checks this service's authoritative status. Cancel-search
still cannot cancel an assigned ride. Confirmed trip completion/cancellation is
reconciled by Matching and leaves the driver OFFLINE for reauthorization.

The initial post-create matching call and immediate cancellation notification
remain best effort. Add a PostgreSQL transactional outbox before requiring
crash-proof notification across a commit/process-failure boundary; a Redis worker
cannot find a new ride whose initial dispatch request never reached Matching.
No live credentials, `.env` files, Keycloak settings, or deployments are modified.

Verification: `go test ./...`, `go test -race ./internal/application/usecase
./internal/adapters/outbound/matching`, `go vet ./...`, and `go build ./cmd/api`.
The matching adapter tests use local OAuth/HTTP servers rather than deployed
Keycloak or Matching Service. Run a real passenger/driver booking after both
services' audiences, service accounts, Google Routes and MQTT are configured.
