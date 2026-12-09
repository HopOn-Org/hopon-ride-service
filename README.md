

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

Passenger cancellation commits a durable outbox event before the worker notifies
`POST /internal/v1/matches/{rideId}/cancel`. Delivery failures are retried, while
Matching independently checks this service's authoritative status. Cancel-search
still cannot cancel an assigned ride. Confirmed trip completion/cancellation is
reconciled by Matching and leaves the driver OFFLINE for reauthorization.

Initial dispatch and cancellation both use the transactional outbox below.
Existing service credentials and Matching Service routes remain in use.

Verification: `go test ./...`, `go test -race ./...`, `go vet ./...`, and
`go build ./...`.
The matching adapter tests use local OAuth/HTTP servers rather than deployed
Keycloak or Matching Service. Run a real passenger/driver booking after both
services' audiences, service accounts, Google Routes and MQTT are configured.

## Step 9: Reliable dispatch and recovery

Apply `migrations/000002_outbox.up.sql`, then
`migrations/000003_dispatch_recovery.up.sql` after the initial migration before
starting this version. If 000002 is already applied, apply only 000003. The upgrade
adds lease tokens and DEAD status, converts previous FAILED events to PENDING,
and adds indexes. It does not backfill old rides; reconcile those explicitly.
Booking commits the ride, initial status history, and exactly one
`ride.dispatch.requested` event in one PostgreSQL transaction. Any insert failure
rolls back all three. Existing unique quote and active-passenger constraints
prevent multiple active rides. Identical booking retries using the same quote
return the original ride, even after quote expiry. Changed vehicle/payment or
another passenger cannot reuse that booking. Concurrent retries resolve through
the existing unique constraints and a lookup of the committed ride.

The booking request no longer calls Matching Service. Events contain the ride ID,
vehicle type, pickup and dropoff; this is internal event data, not the matching
HTTP request contract. The worker maps these fields to the existing matching DTO;
dropoff is not sent to the strict Matching API. No mobile API changes are needed.

Run the API and worker as separate processes against the same database:

```powershell
go run ./cmd/api
# In a second terminal:
go run ./cmd/worker
```

Both load `.env` without overriding existing environment variables. They use the
same DB_HOST/DB_PORT/DB_NAME/DB_USER/DB_PASSWORD/DB_SSLMODE and existing
KEYCLOAK_TOKEN_URL/RIDE_SERVICE_CLIENT_ID/RIDE_SERVICE_CLIENT_SECRET settings.
The worker does not require Google Maps credentials. MATCHING_SERVICE_TOKEN is
unused. No additional client account or DATABASE_URL is required.

The worker claims events atomically using FOR UPDATE SKIP LOCKED and a fresh UUID
lease token. Each event is claimed just before delivery, up to DISPATCH_BATCH_SIZE
per poll; it does not claim a batch that waits while its leases expire. Multiple
workers can run concurrently. Expired leases are reclaimed automatically and old
owners cannot acknowledge, retry or dead-letter the reclaimed event. Claims count
towards DISPATCH_MAX_ATTEMPTS, including interrupted deliveries.

Temporary network errors and HTTP 408/429/5xx use capped exponential backoff with
jitter. Other HTTP failures and malformed events become DEAD immediately. The
existing Keycloak adapter refreshes tokens and retries one 401 before reporting
failure. DELIVERED means an accepted command or a skipped stale dispatch, not an
accepted driver. Dispatch is at least once; a lost acknowledgement can cause a
duplicate HTTP request. Matching must deduplicate by ride ID.

State transitions to CANCELLED or NO_DRIVER_FOUND atomically insert one cancellation
event with history. Cancellation retries independently. Stale dispatches are
acknowledged without sending HTTP. Reconciliation runs independently of delivery
and transitions overdue SEARCHING rides to NO_DRIVER_FOUND, queues cancellation,
and increments the ride version so the existing WebSocket sends the update.
Assignment SQL rejects callbacks after the search deadline; identical persisted
assignments remain idempotent as a ride progresses. Conditional updates resolve
assignment/cancellation/reconciliation races.

MATCHING_SEARCH_TIMEOUT defaults to 90s from booking creation. Set it identically
for API and worker. The Matching Service source defaults DISPATCH_SEARCH_WINDOW
to 60s from enqueue; these are separate limits and delayed delivery reduces the
remaining booking window. Review both policies before rollout. A check before HTTP
cannot eliminate a cancellation race. The checked Matching source has cancellation
tombstones and authoritative ride-state reconciliation; verify deployed behavior
and reservation release in a real passenger/driver test.

Worker defaults are in `.env.example` and `.env`. A lease must exceed request
timeout by at least 10s for acknowledgement. Run the worker in a continuously
running environment; deploy both migrations before starting API/worker. No live
database migration or deployment is performed by this code change.

Run `go test ./...` and `go vet ./...`. For database integration tests, explicitly
set `TEST_DATABASE_URL` to a disposable PostgreSQL test database and run
`go test ./internal/adapters/outbound/postgres -run TestTransactionalOutboxPostgres -v`.
The test uses an isolated schema and local HTTP/OAuth server. It checks rollback,
persistence through a fresh connection, concurrent booking idempotency, HTTP
failure/restart recovery, lost responses, stale lease fencing, cancellation retry,
deadline recovery, assignment/cancellation races, dead-letter requeue, and migration
rollback. The PostgreSQL test never reads `.env`; use a disposable database with
schema/extension permissions. Also run `go build ./...`; race tests can be run with
`go test -race ./internal/application/usecase ./internal/adapters/outbound/matching
./internal/adapters/outbound/postgres` when a C toolchain is available.

Live verification still requires deployed Matching/Keycloak, both mobile apps,
reservation release, and passenger WebSocket delivery. Local HTTP tests do not
prove production service configuration.

Inspect events requiring intervention:

```sql
SELECT id, ride_id, event_type, status, attempts, last_error, created_at
FROM ride_outbox_events
WHERE status = 'DEAD' OR (status = 'PROCESSING' AND locked_until < NOW())
ORDER BY created_at;
```

After investigating and fixing the cause, requeue a selected DEAD event with
`OutboxRepository.RequeueDead`, or:

```sql
UPDATE ride_outbox_events
SET status = 'PENDING', attempts = 0, next_attempt_at = NOW(),
    lock_token = NULL, locked_until = NULL, last_error = NULL
WHERE id = 'REVIEWED_EVENT_UUID' AND status = 'DEAD';
```

Requeued dispatch events still check ride state and deadline. A terminal ride's
dispatch will be skipped; cancellation events can still be delivered. Alert on
DEAD events and worker errors. Logs and last_error contain controlled diagnostics,
not upstream response bodies or credentials.

To roll back, stop workers, roll back the application, then apply
`000003_dispatch_recovery.down.sql` followed by `000002_outbox.down.sql` if needed.
The latter deletes queued events. Coordinate rollout so the old API's synchronous
cancellation path is not used alongside the new worker during migration.

## Step 2: Redis ride status notifications

Apply `000004_ride_status_events.up.sql` after migrations 000001–000003. The new
AFTER INSERT/UPDATE OF status trigger writes `ride_status_outbox` inside the ride
transaction. A notification insert failure rolls back the ride transaction too.
Status changes must increase `rides.version`; unchanged statuses emit no event.
Existing rides are not backfilled. The Step 9 dispatch worker is unchanged.

The API and `cmd/ride-events-worker` use the same REDIS_URL. Local `.env` reuses
the existing Matching Service Redis URL; deployment must inject it independently.
Use a trusted TLS endpoint (`rediss://`) when appropriate; certificate verification
is never disabled. Credentials are not returned in configuration errors. Existing
DB_* configuration is shared; DATABASE_URL is not required. The event worker loads
`.env` and needs only PostgreSQL and Redis, without Google/Keycloak credentials.

Start three separate processes after migration:

```powershell
go run ./cmd/api
# Second terminal:
go run ./cmd/worker
# Third terminal:
go run ./cmd/ride-events-worker
```

The event worker runs continuously. It claims work with SKIP LOCKED and fenced
leases, one event just before delivery, up to RIDE_EVENTS_BATCH_SIZE per poll.
Failed publications retry indefinitely with capped exponential backoff. Expired
leases recover after restarts. Publication and database acknowledgement use
separate bounded contexts. A lost acknowledgement may cause duplicate publication;
ordering across workers is not guaranteed. Clients compare versions and load the
latest PostgreSQL state, so neither duplication nor reordering rolls state back.

Events publish to `hopon:ride:{rideId}:events` with type `ride.status.changed`,
ride ID, version, previous/current status, and transaction event timestamp. This
is a notification hint; WebSockets read the authoritative full ride from PostgreSQL.
A DELIVERED status means Redis accepted PUBLISH, including when no subscriber was
connected. Pub/Sub does not acknowledge receipt by the passenger. See the
[go-redis Pub/Sub documentation](https://redis.uptrace.dev/guide/go-redis-pubsub.html).

WebSocket endpoints both require a Keycloak bearer header, PASSENGER role, and
ride ownership:

| Endpoint | Message types |
| --- | --- |
| `/api/v1/rides/live/{rideId}` | Existing `RIDE_SNAPSHOT`, then status names such as `DRIVER_ASSIGNED` |
| `/api/v1/rides/{rideId}/ws` | `ride.snapshot`, then `ride.status` |

Both envelopes include `ride_id`, `version`, `status`, and the unchanged `ride`
response DTO. The existing passenger hook already supports snapshots, version
checks, REST fallback, token refresh and reconnection. Its URL and event names
remain compatible; no second hook or mobile state manager was introduced.
Location tracking and driver-trip controls remain separate.

The API verifies the subscription before reading the initial snapshot. Normal
updates come from Redis; the old one-second PostgreSQL loop is removed. Duplicate
or older notifications are ignored. A fresh snapshot is read on every WebSocket
connection and after Redis resubscribes. WS_SYNC_INTERVAL (default 60s, minimum
10s) provides safety synchronization while connected. Terminal state sends the
final snapshot and closes normally; token expiry closes with code 4001. Native
clients omit Origin. Browsers require same-host Origin by default, or an exact
comma-separated WS_ALLOWED_ORIGINS allowlist. JWTs never go in URL query strings.
API shutdown cancels active WebSocket request contexts.

Settings in `.env.example`:

```dotenv
REDIS_URL=
WS_ALLOWED_ORIGINS=
WS_SYNC_INTERVAL=60s
RIDE_EVENTS_POLL_INTERVAL=1s
RIDE_EVENTS_PUBLISH_TIMEOUT=5s
RIDE_EVENTS_LEASE_DURATION=180s
RIDE_EVENTS_RETRY_BASE=2s
RIDE_EVENTS_RETRY_MAX=60s
RIDE_EVENTS_BATCH_SIZE=10
```

API startup checks Redis connectivity. While an established subscription recovers,
the safety sync still reads PostgreSQL. A failed new WebSocket handshake returns
503, allowing the passenger's existing REST fallback to synchronize.

Tests use local miniredis and an optional isolated PostgreSQL schema. They cover
trigger atomicity, the full lifecycle, unversioned update rejection, lease recovery,
concurrent claiming, Redis failure/retry, multiple API instances, snapshot startup
races, reconnect, fallback sync, role/ownership/origin checks, JWT expiry, and no
one-second reads. The PostgreSQL integration test also exercises an authenticated
assignment callback through the trigger, publisher and Redis to a real WebSocket.
Run it with TEST_DATABASE_URL as described above. No test connects to the live
Redis URL. Deployment and real device/UI verification still need to be performed.

Inspect notification delivery:

```sql
SELECT ride_id, ride_version, previous_status, ride_status, delivery_status,
       attempts, next_attempt_at, last_error, delivered_at
FROM ride_status_outbox
ORDER BY created_at DESC
LIMIT 30;
```

Build any process using the Go 1.27 Docker builder matching go.mod:

```powershell
docker build --build-arg APP_TARGET=api -t hopon-ride-api .
docker build --build-arg APP_TARGET=worker -t hopon-ride-dispatch-worker .
docker build --build-arg APP_TARGET=ride-events-worker -t hopon-ride-events-worker .
```

To roll back notifications, stop the events worker and roll back the API before
applying `000004_ride_status_events.down.sql`. This drops the trigger and deletes
the status notification queue; Step 9's dispatch/cancellation outbox is separate.

## Step 5: Driver trip lifecycle

Driver APIs require the verified DRIVER role. The Ride Service resolves the driver
profile via Identity's authenticated `GET /api/v1/drivers/me`, using the same bearer
token. Matching stores this profile ID in rides.driver_id; it is not necessarily
the Keycloak subject. No driver ID from the request body, query or mobile profile
is trusted. Configure IDENTITY_SERVICE_URL (the existing Identity Service origin)
and ensure driver tokens have the Ride and Identity API audiences/permissions.
Identity outages fail closed with 503; ownership/role failures cannot change trips.

| API | Response |
| --- | --- |
| GET /api/v1/driver/rides/active | `{ "ride": <full ride DTO> }` or `{ "ride": null }` |
| GET /api/v1/driver/rides/{rideId} | Assigned driver's full ride, including completed trips; other drivers receive 404 |
| GET /api/v1/driver/rides/history | Driver's rides using the existing list policy |
| POST /api/v1/rides/{rideId}/arrive | DRIVER_ASSIGNED → DRIVER_ARRIVED |
| POST /api/v1/rides/{rideId}/start | DRIVER_ARRIVED → IN_PROGRESS |
| POST /api/v1/rides/{rideId}/complete | IN_PROGRESS → COMPLETED |

Active-ride reads now use the envelope above rather than returning the DTO directly.
Only the target state is an idempotent success. Repeated or concurrent identical
commands produce one transition, timestamp, history row and trigger event. An
arrival retry after the trip starts returns a conflict so the caller resynchronizes.
Skipping arrival/start is rejected. Completion saves the accepted estimated fare
once; further completion requests retain that final fare. No payment or fare
adjustment logic is introduced here. No new migration is needed beyond Step 2's
000004 trigger, which supplies passenger updates for all three transitions.

The Driver App has a protected active-ride route, a dashboard entry, and navigation
from confirmed offer assignment. Its REST adapter uses the Ride Service base URL,
the existing token refresh mechanism and bounded requests. The active-trip controller
serializes commands, rejects stale refreshes, invalidates work on blur/logout,
recovers by ride ID after a lost response, and retains completed fare until Done.
Foreground synchronization runs every 15 seconds; assignment confirmation has a
short, bounded retry window when its acknowledgement precedes the commit.

Matching's existing Step 10.7 worker continues monitoring ASSIGNED rides through
dispatch-state reconciliation. Its terminal path calls FinishRide for COMPLETED
or CANCELLED, releases/finalizes reservations and requires fresh online
authorization. No guessed completion endpoint or direct Redis key mutation is
added. Finishing a trip does not automatically mark the driver AVAILABLE.

Tests cover ownership, state sequencing, retries/concurrency, final fare, and trusted
driver-profile mapping. With TEST_DATABASE_URL set, the PostgreSQL integration suite
also exercises ten simultaneous HTTP requests for each command, checking a single
event/history transition and passenger WebSocket update at every step. It confirms
completed-trip retrieval/history and `{ "ride": null }` after completion. Identity,
JWT and Redis use local test servers. Verify actual device navigation, deployed
token audiences and Matching reservation cleanup before considering the live
Step 5 checklist complete.

## Step 6: Assigned-driver GPS and ETA

`GET /api/v1/rides/{rideId}/tracking/ws` is separate from the status socket. It
requires the existing JWT, PASSENGER role, valid ride UUID, passenger ownership,
and an assigned driver in DRIVER_ASSIGNED/DRIVER_ARRIVED/IN_PROGRESS. Searching or
terminal rides cannot open a stream. No supplied driver ID is used to subscribe.
Native clients use bearer headers (empty Origin is supported); browser origins
follow the status socket's same-host/allowlist policy. Expired tokens close with 4001.

The Location & Matching Redis Lua GPS update now publishes a private channel
`hopon:driver:{driverId}:location` after committing the validated state. The event
contains driver_id, vehicle_id, latitude, longitude, recorded_at_ms and updated_at_ms.
Duplicate/stale/rejected GPS does not publish. BUSY drivers publish but remain out
of the available-driver H3 index; OFFLINE drivers do not publish to this channel.
The existing global nearby-driver channel remains unchanged. Deploy the Matching
worker change too; Redis ACLs must allow the new PUBLISH/SUBSCRIBE channel pattern.

The hash contract remains `driver:{id}:state` with lat/lng/vehicle_id plus Unix
millisecond recorded_at and updated_at. Ride Service reads the initial snapshot
after subscribing and reloads snapshots after reconnect and periodically. Both the
device timestamp and ingestion time must be fresh, with at most five seconds of
future skew. Vehicle identity is matched to the assigned ride. GPS ordering uses
recorded_at, never ingestion time. The socket emits RFC3339 timestamps and hides
coordinates and ETA when stale or terminal. No GPS history table is introduced.

Ride state/ownership is checked before every GPS or ETA emission and at the
bounded fallback interval. A changed assigned driver closes the stream. Terminal
updates contain no coordinates/ETA and close normally, even without a status
publication. This limits missed-Pub/Sub revocation; like any read-before-send
check it cannot eliminate the final database-read/network-write race entirely.

Google Routes uses traffic-aware DRIVE, distance, duration and encoded polyline.
GPS is sent immediately; ETA requests run asynchronously with a timeout and do
not block movement or termination. Recalculation is throttled per connection,
starts immediately for fresh GPS and after a pickup/destination change, and never
starts for stale GPS. Arrived drivers have no driving ETA. Errors leave ETA absent
instead of inventing zero arrival time. Standard DRIVE is an approximation for TUK.
For the Routes request contract see
[Google Compute Routes](https://developers.google.com/maps/documentation/routes/compute_route_directions).

The existing Passenger App Android map displays the assigned marker and route and
hides nearby cars/quote routing after assignment. The ride-status screen also has
a native tracking map. MarkerMotion interpolates positions; stale coordinates are
hidden rather than animated. The native hook validates messages and timestamps,
filters ride versions/GPS order, refreshes rejected tokens, restores ride state
on reconnect and suspends while backgrounded. The status socket stays authoritative.
Browser builds use a placeholder until a secure ticket-based transport exists.
No mobile dependencies or native map configuration were changed.

Settings in `.env` and `.env.example`:

```dotenv
TRACKING_GPS_MAX_AGE=30s
TRACKING_ETA_INTERVAL=20s
TRACKING_ROUTES_TIMEOUT=8s
TRACKING_SYNC_INTERVAL=5s
```

The sync interval is bounded to 1–10 seconds and ETA interval to at least five
seconds. Each active tracking socket performs these safety reads. ETA computation
is currently per connection; several devices for a ride may cause duplicate paid
requests. Shared per-ride caching/subscriptions are a future scale optimization.
The passenger conservatively hides GPS after 30 seconds locally. Keep that bound
aligned if changing the server freshness policy. Existing Redis/Google/Keycloak
configuration is reused. No new migration is required.

Local tests cover ownership/roles, inactive rides, stale recorded timestamps,
wrong-driver filtering, snapshot parsing, Google request/error handling, target
switching, no ETA-per-GPS calls, terminal revocation while ETA is pending, and
subscription cleanup. Matching's new publication test runs its actual Lua script
against dedicated real Redis and verifies duplicate and BUSY behavior.
Passenger tests exercise parsing, stale/terminal handling, route corruption and
marker interpolation, alongside existing status/nearby/booking checks.

Live verification still requires MQTT through deployed EMQX, the updated Matching
worker, real GPS movement, Google billing/key permissions, reconnects and actual
device rendering. No production Redis, Google request, migration or deployment
is performed by the implementation tests.
