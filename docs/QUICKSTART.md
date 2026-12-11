# ReproService quickstart

ReproService sits between the services of a system you run in Docker Compose. It drops,
delays or fails chosen HTTP calls, checks a business invariant in the system's database
after each run, and shrinks a failing set of faults to the smallest one that still breaks
the invariant. Everything runs on your machine; only `127.0.0.1` ports are published.

This guide takes about 15 minutes: 5 to see the demo, 10 to connect your own system.

## 1. Requirements

- Docker with the Compose plugin (`docker compose version` works), about 2 GB free disk.
- `bash` and `curl` (on Windows: Git Bash).
- Free local ports 7000 and 8080 (or see "Ports" below).

## 2. See it work (one command)

```
git clone https://github.com/nalrematvonessahk/reproservice.git
cd reproservice
scripts/quickstart.sh
```

The script builds and starts the demo stand (shop: `orders` calls `payments` and
`inventory` through the proxy), then:

1. imports `config/scenario.example.json`: drop the response of the first `POST /charge`
   after `payments` has already charged;
2. runs it: `orders` does not see the answer, retries, and the customer is charged twice.
   The oracle reports `ORIGINAL_FAILURE` for the invariant `payment_exactly_once`;
3. reduces the fault set with ddmin and prints the minimal cause.

Open the web UI at http://localhost:8080 to see the run, its events and the reduction.
Export the evidence of a run with `curl -s http://127.0.0.1:7000/api/runs/<run_id>/export`.

Stop: `docker compose -f deploy/docker-compose.yml down` (add `-v` to drop the data too).

**Ports.** If 7000 is taken (on macOS AirPlay uses it): `REPRO_CONTROLLER_PORT=7100 scripts/quickstart.sh`.
The UI port is `REPRO_WEB_PORT` (default 8080).

## 3. Connect your own system

Start from the template `deploy/templates/own-system/`. A complete, working example of a
filled-in template is the booking demo: `deploy/docker-compose.booking.yml` and
`deploy/booking/` (`deploy/booking/README.md`).

```
cp -r deploy/templates/own-system ../my-stand
cd ../my-stand
```

Set `REPRO_SOURCE` to the path of this checkout (relative to `my-stand` or absolute),
then work through the five steps.

### Step 1: put your services in the compose file

Replace the example `app-db`, `entry` and `dependency` services in `docker-compose.yml`
with yours. Keep them on the `repro-net` network. Your system must meet three rules:

| Rule | Why |
|---|---|
| Calls you want to fault go to `http://proxy:9000/<target>/<path>` instead of the real service, with headers `X-Logical-Operation`, `X-Source`, `X-Run-Id`, `X-Attempt` | The proxy matches faults on these values (the selector) and scopes them to one run |
| The entry service writes the run id it receives into every row it creates | Reset, the run fence and the oracle find the rows of a run by this value |
| Every service answers `GET /healthz` with 200 | The controller checks health before each run |

The headers are passed through: the entry service receives `run_id` and
`logical_operation` in its request (step 3) and sends them on to its own calls;
`X-Attempt` is the 1-based attempt number of a retried call.

### Step 2: routes (`stand/routes.json`)

One entry per target that your services call through the proxy:

```json
{ "routes": [ { "target": "payments", "upstream": "http://payments:8082" } ] }
```

A target is one path segment (`[a-z0-9_-]`). The upstream may have a base path.

### Step 3: the run's request (`stand/workload.json`)

The HTTP request the controller sends to start one run. `{{run_id}}` and
`{{logical_operation}}` are filled in (in the URL, header values and body strings):

```json
{ "method": "POST", "url": "http://entry:8080/operations",
  "body": { "operation_id": "{{run_id}}", "run_id": "{{run_id}}", "logical_operation": "{{logical_operation}}" } }
```

A status of 500 or more counts as a failed operation (`failure_status` changes it).

### Step 4: reset and seed (`stand/reset-profile.json`, `stand/seed.sql`)

List the tables runs write to, each with the column holding the run id. Before every run
they are emptied and `seed.sql` is applied; writes from any other run are rejected.
Tables you leave out (reference data) are never touched.

```json
{ "tables": [ { "name": "operations", "run_column": "operation_id" } ] }
```

### Step 5: the invariant (`stand/oracle-catalog.json`)

A read-only SQL query that returns one count for the run (`$1` is the run id), the
expected value and which direction is the failure you are hunting:

```json
{ "invariants": [ { "id": "effect_exactly_once",
  "query": "SELECT count(*) FROM side_effects WHERE operation_id = $1",
  "expected": 1, "original_failure": "above" } ] }
```

Also set `TESTAPP_DATABASE_URL` and `HEALTH_URLS` of the controller to your database and
services (marked TODO).

### Run it

```
docker compose -f docker-compose.yml up -d --build
curl -s http://127.0.0.1:7300/healthz
curl -s -X POST http://127.0.0.1:7300/api/scenarios -H 'Content-Type: application/json' -d @stand/scenario.json
```

Edit `stand/scenario.json` first: its selector names your source, target, method, path
and attempt, and its `invariant_id` one from your catalog. Then start runs and reductions
as in section 2 (`POST /api/runs`, `POST /api/runs/<id>/reduce`), or from CI with
`reprocli` (`internal/cli/README.md`).

**If the controller does not start**, `docker compose logs controller` names the problem:
an invalid profile, catalog or workload is refused with the exact field; a table in the
reset profile that does not exist fails the fence migration with its name.

## 4. Published images

The core images are public on the GitHub Container Registry, built by
`.github/workflows/images.yml` for every version tag. First release: `v0.1.0`.

| Image | |
|---|---|
| `ghcr.io/nalrematvonessahk/reproservice-controller:v0.1.0` | API, run lifecycle, reset, oracle, reducer |
| `ghcr.io/nalrematvonessahk/reproservice-proxy:v0.1.0` | fault-injecting HTTP proxy |
| `ghcr.io/nalrematvonessahk/reproservice-web:v0.1.0` | web UI (its API address is fixed at build time to `http://127.0.0.1:7000`) |

With the template you can skip building the core:

```
export REPRO_IMAGE_PREFIX=ghcr.io/nalrematvonessahk/reproservice REPRO_TAG=v0.1.0
docker compose pull controller proxy
docker compose up -d --no-build
```

The template still reads `deploy/sql/metadata_schema.sql` from `REPRO_SOURCE`, so keep a
checkout of the same version (`git checkout v0.1.0`).

## 5. Limits

- HTTP/JSON between services; one request starts a run; the invariant is a SQL count.
- One run at a time per stand. Not for production traffic.
- Licence: MIT (`LICENSE`).
