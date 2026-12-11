# Booking demo stand (DEMO-79)

A second, small system under test in another domain, to show that the ReproService core
is not tied to the payments demo. The controller and the proxy are the same images as in
the first demo; everything specific to booking is configuration.

## System

- `booking` (`demo/services/booking`, port 8091): `POST /book {booking_id, logical_operation, run_id, room}` records a booking, asks hotel for a quote, then holds the room. Both calls go through the proxy (`/hotel/quote`, `/hotel/hold`) with the selector headers, and each is retried once, without jitter, on a transport failure or a 5xx answer.
- `hotel` (`demo/services/hotel`, port 8092): `POST /quote` reads the static `rooms` table; `POST /hold` inserts a hold and does **not** deduplicate. A lost hold response that booking retries holds the room twice for one booking: the bug the demo reproduces.
- Database `booking`: `rooms` (static reference data from `schema.sql`, never written by a run), `bookings` and `room_holds` (owned by the platform).

## Stand profile

| Part | File / setting |
|---|---|
| Owned tables and run column | `reset-profile.json`: `bookings`, `room_holds` keyed by `booking_id` |
| Seed | `seed.sql` (empty: every run starts with no bookings and no holds) |
| Run workload | `workload.json`: `POST http://booking:8091/book`, `booking_id` = `{{run_id}}`, room `101` |
| Invariants | `oracle-catalog.json`: `hold_exactly_once` (original failure: above 1), `confirmed_booking_is_held` |
| Proxy routes | `ROUTES=hotel=http://hotel:8092` in `deploy/docker-compose.booking.yml` |
| Stand name (FR07) | `STAND_PROFILE=booking-demo` |

Scenario: `config/booking/double-hold.json` (`drop-hold` drops the first hold response; `delay-quote-decoy` delays the quote and is not needed for the failure).

## Run

```
docker compose -f deploy/docker-compose.booking.yml up -d --build
curl -s http://127.0.0.1:7200/healthz
REPRO_BOOKING_CONTROLLER_URL=http://127.0.0.1:7200 go test -tags=integration -run Booking ./tests/integration/
```

It is a separate Compose project (`reproservice-booking`) with its own internal network and databases, so it runs next to the first demo stand. Only the controller is published, on `127.0.0.1:7200` (`REPRO_BOOKING_PORT`). No web UI is included; the UI build points at one controller URL.

## Limits

- One logical operation, one room; no concurrency between bookings.
- Not used by the DEMO-50 experiment yet: the harness and its campaign configs target the first stand.
