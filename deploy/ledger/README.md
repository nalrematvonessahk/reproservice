# Ledger demo stand (FR15)

A third, small system under test whose services talk gRPC. It shows that the same
ReproService core faults gRPC calls as it does HTTP calls. The controller and the proxy are
the same images as in the other demos; everything specific to the ledger is configuration.
Design: `docs/18-grpc-fault-injection.md`.

## System

- `transfer` (`demo/services/transfer`, HTTP port 8094): `POST /transfer {transfer_id, logical_operation, run_id, account, amount_cents}` records a transfer, reads the balance with `LedgerService/GetBalance`, then calls `LedgerService/Debit`. Both are unary gRPC calls to `proxy:9100` (the proxy's route for ledger) with the selector as metadata. Each call is retried once on `UNAVAILABLE`, `INTERNAL`, `UNKNOWN` or `DEADLINE_EXCEEDED`.
- `ledger` (`demo/services/ledger`, gRPC port 9200, health on HTTP port 8093): `demo.ledger.v1.LedgerService` (`proto/demo/ledger/v1/ledger.proto`). `Debit` inserts a row and does **not** deduplicate. A lost Debit response that transfer retries debits the account twice: the bug the demo reproduces.
- Database `ledger`: `accounts` (static reference data from `schema.sql`, never written by a run), `transfers` and `debits` (owned by the platform).

## Stand profile

| Part | File / setting |
|---|---|
| Owned tables and run column | `reset-profile.json`: `transfers`, `debits` keyed by `transfer_id` |
| Seed | `seed.sql` (empty: every run starts with no transfers and no debits) |
| Run workload | `workload.json`: `POST http://transfer:8094/transfer`, `transfer_id` = `{{run_id}}`, account `acc-001`, 2500 cents |
| Invariants | `oracle-catalog.json`: `debit_exactly_once` (original failure: above 1), `completed_transfer_is_debited` |
| Proxy routes | `GRPC_ROUTES=ledger@:9100=ledger:9200` in `deploy/docker-compose.ledger.yml` |
| Stand name (FR07) | `STAND_PROFILE=ledger-demo` |

Scenarios:

- `config/ledger/double-debit.json`: `drop-debit` resets the stream of the first Debit after ledger recorded it; `unavailable-balance-decoy` answers the first GetBalance with `UNAVAILABLE` before it reaches ledger and is not needed for the failure.
- `config/ledger/error-before-debit.json`: `UNAVAILABLE` on the first Debit before it reaches ledger. Expected outcome `PASS`: the retry debits once.

## Run

```
docker compose -f deploy/docker-compose.ledger.yml up -d --build
curl -s http://127.0.0.1:7400/healthz
REPRO_LEDGER_CONTROLLER_URL=http://127.0.0.1:7400 go test -tags=integration -run Ledger ./tests/integration/
```
