# controller

API and run lifecycle; owner Tamerlan.

Implemented (Go, 14 November 2026): HTTP API (`/api/scenarios`, `/api/runs`, events, cancel, reduce, export), run states VALIDATING→RESETTING→READY→RUNNING→ASSERTING→COMPLETED with CANCELLED/INFRA_ERROR, a Postgres metadata store (`internal/controller/store`), idempotency by `(scenario_id, idempotency_key)`, 409 when the stand is busy. Checked end to end on the real docker-compose stand: the scenario `config/scenario.example.json` reproduces a double payment, `POST /reduce` confirms the minimal set of interventions. Integration tests: `tests/integration/integration_test.go` (`go test -tags=integration ./tests/integration/...`).

Update 18 November 2026 (DEMO-52, details and results: VERIFICATION.md):

- Outcome classification (`classify` in `orchestrator.go`), precedence: TIMEOUT > INAPPLICABLE > ORIGINAL_FAILURE > OTHER_FAILURE > PASS. TIMEOUT — checkout did not finish within 15 s (the context belongs to the controller; orders passes the request context, so an interrupted checkout does not keep retrying), even if the duplicate payment managed to go through. INAPPLICABLE — some active intervention fired not exactly once (the proxy returns the counters in the answer to `DELETE /admin/runs/{id}/activate`, field `fired`). ORIGINAL_FAILURE — only a duplicate payment; a missing payment is OTHER_FAILURE. A Reset error or an oracle error is INFRA_ERROR, not a verdict.
- `POST /api/runs/{id}/reduce` (synchronous): algorithms `ddmin`, `sequential`, `dependency_aware`, `ddmin` by default; an unknown algorithm — 422 `UNKNOWN_ALGORITHM`; a busy stand — 409. Answer: `reduction_id, run_id, state, accepted_intervention_ids, confirmed, one_minimal, unstable, runs_used, max_runs, max_seconds, confirmation_runs, cache_hits, skipped_invalid, stop_reason, error?, duration_ms`. The scenario budget is capped at 100 runs / 10 minutes. Reducing the same run again is allowed (candidate IDs `<run>-<reduction>-c<N>`).
- `GET /api/reductions/{id}` — the saved reduction record (table `reductions`; created in `deploy/sql/metadata_schema.sql` and idempotently in `store.EnsureSchema` at start). An unknown ID — 404 `REDUCTION_NOT_FOUND`.
- `POST /api/runs/{id}/cancel`: if the run or its reduction is executing — `{"status":"cancel_requested"}`; the run gets CANCELLED (not PASS), the reduction ends with `stop_reason` `CANCELLED` and the last confirmed set, the parent run does not change. If the run has already finished — 200 `{"status":"not_running","state":...}`, the result is not rewritten.

Coverage: the controller's package tests (`orchestrator_test.go`, 23 tests, in-memory fakes of the store/runner/oracle/proxy/SUT) and the integration tests `tests/integration/acceptance_test.go`. TIMEOUT was checked only by unit tests and was not triggered on the live stand (the orders demo client cuts the call after 3 s → 502 → OTHER_FAILURE). *Since 8 December 2026 (DEMO-63) TIMEOUT is triggered live: `tests/integration/timeout_test.go`, details in VERIFICATION.md, section DEMO-63.*

Not implemented / not checked: one run executes at a time (one process); the `runs.runs_consumed` column is not used (the budget is stored in the `reductions` record). The six-scenario comparison experiment of tests/EVALUATION.md was run later (DEMO-50, 9 December 2026).

Contract: docs/07-architecture.md. Acceptance: docs/06-requirements.md. The UX prototype is kept separately in prototype/.

Candidate persistence (18 November 2026): `candidates` has one row per execution (screening and confirmations). The row of the screening run of a candidate that reproduced the original failure holds the reducer's verdict: `accepted=true` and `confirmations=3` if the candidate was confirmed 3/3; if it is unstable or a stop (budget, cancel, infra) came in the middle of the confirmation — `accepted=false` and `confirmations` = the number of confirmation runs that reproduced the failure (0–2). Confirmation rows and rows that did not reproduce the failure stay `false`/0, so `WHERE accepted` gives exactly the accepted candidates, and `SUM(confirmations)` equals `confirmation_runs` of the accepted ones. The verdicts are written at the end of the reduction (also on a cancel); if the process crashes in the middle of a reduction they are not written.

Update 3 December 2026 (details: VERIFICATION.md):

- **FR07, pinning the environment.** On `POST /api/scenarios` the scenario environment is bound to the stand (`environment.go`):
  - `seed_hash` = `TO_BE_COMPUTED` or empty → the hash of the stand's seed file;
  - `checkout_timeout_ms` 0 → 15000;
  - empty `image_digests` → the stand's image IDs, if known.
  - Explicit values that differ from the stand give **409 `ENVIRONMENT_MISMATCH`** with a list `mismatches: [{field, pinned, actual}]`. A new version for this stand is created explicitly: `POST /api/scenarios?repin=true`.
  - `POST /api/runs` and `POST /api/runs/{id}/reduce` for a version whose environment no longer matches the stand answer with the same 409 before the stand is taken.
  - The stand description comes from `STAND_PROFILE` and `STAND_IMAGE_DIGESTS`. `scripts/stand-up.sh` fills in the second one; without it digests are not compared, and the controller logs this at start.
- **NFR01.** The list of endpoints is defined by one table `apiRoutes`. `TestAPIRoutes_ExactAllowList` pins that there are no endpoints for compose, SQL or shell.
- The `POST /api/scenarios` answer contains `environment`: the environment the version is bound to. The UI shows and exports exactly this, not the placeholder from the file.

Update 7 December 2026 (DEMO-74, FR02/FR09: isolation between runs and a safe end of a run; results: VERIFICATION.md):

- **End of the run before the verdict.** After checkout the controller does: (1) `Settle` in the proxy — stop admitting and wait for the run's requests in flight, window = `checkout_timeout` (15 s); (2) `Deactivate` — end the run scope in the proxy and get `fired`/`blocked` and the counters; (3) `Seal` the fence of the test-app DB. Only after that — ASSERTING and the oracle. Requests that did not finish within the window, late ones (`late_rejected`) or ones with an unknown outcome (`ambiguous`) → **INFRA_ERROR** with the reason `settlement incomplete …`, `… arrived after …` or `… without a known outcome`; no verdict (PASS or other) is given in this case.
- **Cancel and TIMEOUT.** Settle is skipped: the run scope is ended in the proxy at once (delayed and held requests are not forwarded), then `Seal`. The cleanup runs in a context that does not depend on the cancelled one (`context.WithoutCancel`) and is bounded by 10 s per step; the stand is released only after it. A cancelled run is CANCELLED, as before.
- **Stand recovery.** If the end of the previous run failed (a settle/deactivate/seal error, an error or an ambiguous answer of `Activate`, a Reset error), and for the first run after start, the next run does `AbortActive` in the proxy (0 requests in flight must remain) and `SealAll` before Reset. If this fails, the run gets INFRA_ERROR "stand recovery failed, run not admitted" and is not admitted to the stand.
- **Controller start.** After `EnsureSchema` — the fence migration (`EnsureFence`) and `SealAll`, then `MarkInterrupted`: runs in unfinished states get INFRA_ERROR ("controller restarted while the run was in progress; its outcome is unknown"), reductions that were executing get the new state **`INTERRUPTED`** with `stop_reason` `INFRA_ERROR`. History is not deleted.
- **Events.** `POST /api/runs/{id}/events` records an event only while the run is not in a final state (checked in the same transaction, `FOR SHARE`): an event of a finished run — **409 `RUN_FINALIZED`**, of an unknown one — 404, a body `run_id` that differs from the path — 400. Repeating the same `event_id` is still idempotent.
- **Tests.** `lifecycle_test.go` (13): the order settle → deactivate → seal → oracle, the settle window; an unfinished, late, ambiguous end → INFRA_ERROR without calling the oracle; cancel during checkout and during settle; TIMEOUT; an early error after Reset; recovery only when needed and blocked admission when recovery fails (requests in flight, a SealAll error); a failed Activate marks the stand; the stand is held until the cleanup ends; cleanup with a live context. `store/store_db_test.go` (2, needs `REPRO_TEST_PG_DSN`): events only for an unfinished run, `MarkInterrupted` closes only what is unfinished.

## Invariant catalog

- `ORACLE_CATALOG` points to the operator's invariant catalog; unset means the demo catalog (`payment_exactly_once`). An invalid catalog stops the controller at start. Format and guarantees: `internal/oracle/README.md`.
- `POST /api/scenarios` refuses an `invariant_id` the catalog does not register with `422 UNKNOWN_INVARIANT`, before anything is stored (`invariant_import_test.go`).
- ORIGINAL_FAILURE versus OTHER_FAILURE now follows the invariant's `original_failure` direction from the catalog; for `payment_exactly_once` it is unchanged (a duplicate charge is the original failure, no charge is a different one).

## Workload profile (DEMO-77)

- The run's business operation is no longer the hardcoded `POST {ORDERS_URL}/checkout`. `WORKLOAD_PROFILE` points to a JSON file with one HTTP request: `method`, absolute http(s) `url`, optional `headers`, optional JSON `body`, optional `failure_status` (lowest status that counts as a failed operation, default 500). Unset means the demo checkout on `ORDERS_URL`, byte-for-byte the request sent before; `config/workload-profile.example.json` spells it out. An unreadable or invalid profile stops the controller at start.
- Placeholders: `{{run_id}}` (the run id: the correlation key the oracle queries and the value the run fence admits, so the system under test must write it into the rows of the run) and `{{logical_operation}}` (first intervention's logical operation, or the scenario id). They are replaced in the URL (path-escaped), header values and every string of the body; the body is re-encoded, so a run id cannot break the JSON. Any other `{{...}}` is rejected at load.
- Validation: upper-case method, absolute http(s) URL, valid header names, one-line header values, valid JSON body, `failure_status` 200-599, unknown fields rejected. The profile is operator configuration, like the invariant catalog and the reset profile; scenarios and the API cannot change it (ADR-004).
- Classification is unchanged: a transport error or a status at or above `failure_status` is a failed operation (OTHER_FAILURE unless the invariant is violated); a call that outlives the checkout window is TIMEOUT.
- Tests: `workload_test.go` (default request equals the old demo request, a second profile with another method, path and header placeholders and a nested body, failure status, bodyless request, deadline reported as a timeout, rejected documents, the shipped example).
- Limits: one request per run; no response checks beyond the status; the profile is not part of the pinned FR07 environment.

## Package layout and gRPC control plane (10 December 2026)

Design: [docs/17-architecture-v2.md](../../docs/17-architecture-v2.md) (ADR-006, ADR-007).

- The controller is now `internal/controller` (a library: `Config`, `LoadConfig`, `Run`) plus
  `cmd/controller`. Runner, oracle and reducer stay in-process behind the orchestrator's
  interfaces (ADR-006).
- The public REST API is specified in `api/openapi/controller.v1.yaml`; `openapi_test.go`
  fails if the route table and the specification list different operations.
- `POST /internal/runs/{run_id}/events` is removed from the public port. The proxy records
  events through `EventIngestService` on `EVENTS_ADDR` (default `:7001`), which is not
  published to the host (NFR01). Refusals: `RUN_FINALIZED` (FAILED_PRECONDITION),
  `RUN_NOT_FOUND` (NOT_FOUND), `INVALID_EVENT` (INVALID_ARGUMENT).
- The proxy is driven through `ProxyControlService` (`PROXY_CONTROL_ADDR`, e.g. `proxy:9001`);
  the client sets a deadline of wait + 3 s on every call. The proxy interface of the
  orchestrator now takes a context; ending a run uses a context detached from the run's
  cancellation, as before.
- Operations: JSON logs (`log/slog`, `LOG_LEVEL`), graceful shutdown of both servers on
  SIGINT/SIGTERM, configuration validated at start (`config.go`).
