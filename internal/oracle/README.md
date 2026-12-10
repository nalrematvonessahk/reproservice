# Oracle

Checks a business invariant against the test-app database after a run and returns a
verdict with the invariant ID, the expected value and the actual value (FR06). A check
that cannot run is an infra error, never a violation.

## Invariant catalog

Invariants are registered in a catalog that the stand operator owns. The controller reads
it once at start from the path in `ORACLE_CATALOG`. When the variable is unset, the
controller uses the shipped default catalog (`catalog.default.json`), which holds only the
demo invariant `payment_exactly_once`. An operator catalog replaces the default one and
is not merged with it. A missing or invalid catalog file stops the controller.

Scenarios and the API only name an invariant ID. SQL never arrives through a scenario
file, the UI or the API (ADR-004). Scenario import refuses an ID the catalog does not
register with `422 UNKNOWN_INVARIANT`, before anything is stored or run.

Example: `config/oracle-catalog.example.json`.

| Field | Meaning |
|---|---|
| `id` | `^[a-z][a-z0-9_]{0,63}$`, unique in the catalog |
| `description` | Optional, for people |
| `query` | One SQL statement that returns one integer. The run's correlation key (today the order ID, which equals the run ID) is the only input and is passed as the bind parameter `$1`. No other placeholders are allowed |
| `expected` | The value that means the invariant holds |
| `original_failure` | Which violation is the failure the scenario reproduces: `above` (actual > expected), `below` (actual < expected) or `any`. A violation in the other direction is `OTHER_FAILURE` |
| `timeout_ms` | Optional, 0–60000; the default is 5000 |

## Guarantees

- Each query runs in its own `READ ONLY` transaction under its timeout. A query that tries
  to write, including a data-modifying CTE, fails with an infra error and changes nothing
  (`readonly_db_test.go`, and the live check in VERIFICATION.md).
- The correlation key is always a bind parameter and is never put into the query text.

## Tests

- `catalog_test.go`: catalog validation, default and file loading, verdict direction,
  the query path with an operator catalog.
- `oracle_test.go`, `oracle_query_test.go`: `payment_exactly_once` (DEMO-55).
- `readonly_db_test.go`: needs `REPRO_TEST_PG_DSN` (a disposable PostgreSQL) and is
  skipped without it.

## Limits

- The correlation key is still the order ID that the demo workload uses; the workload
  itself is not configurable yet.
- Only integer counts are compared. Checks through the system's HTTP API are not
  supported yet.
