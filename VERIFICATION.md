# Verification of the prepared package

Date: 14 October 2026.

- Structure and required files: checked by scripts/validate_package.py.
- JSON and diagram XML: parse; 22 unique tasks with valid local dependencies.
- YouTrack import: the dry run builds 22 request bodies; no network or server was used. The real assignment of custom fields was not checked.
- PPTX: 12 slides; structure, size, fonts, re-import and all PNG previews checked. Microsoft PowerPoint itself was not started.
- SVG: all three diagrams rendered and viewed.
- UX JavaScript: the transitions failure → reduction → compare → export, the synthetic labelling, the blocking of reduction on PASS and reset checked in a DOM simulation.
- A full browser check of the mockup was not done: the environment had no browser and the Chromium download failed. Before showing it, open the HTML in Chrome/Edge and check the desktop and mobile window.
- The backend, the Docker stand and the algorithms are not implemented; no load or integration tests were run. (Outdated, see the updates below: the backend and the stand were implemented and run on 14 and 18 November 2026; load tests have still not been run.)

This is a check of the preparation artifacts, not a report on validating the research hypotheses.

Also: 50 sheets / 291 topics of the source table were checked; there is no exact match. The key sections of S01/S02/S09 were compared with the full texts. The protocol now includes a common validation of all baselines and a ban on pruning by a single observed link. These are design changes, not experimental measurements.

## Update: 14 November 2026

The backend and the Docker stand are implemented (Go: controller/proxy/runner/oracle/reducer, the orders/payments/inventory demo services, PostgreSQL ×2) and started in this environment with `docker compose -f deploy/docker-compose.yml up -d --build`. This is the first real (not synthetic) run of the platform; at the time it had not been reviewed by Aldiyar, Askhat or the supervisor (the team review took place on 11 December 2026, see the last update).

Checked by real execution, not by simulation:
- `config/scenario.example.json` (one `drop_response_after_success` intervention) reproduces a double payment: the proxy completes the request to payments successfully, drops the connection to orders, orders retries, payments (deliberately not idempotent in this demo) creates a second payment row; the oracle (`payment_exactly_once`) records the violation. Result: `COMPLETED` / `ORIGINAL_FAILURE`.
- `config/scenarios/multi-fault-demo.json` (two interventions, one of them a decoy that does not affect the invariant) is correctly reduced by `POST /api/runs/{id}/reduce` with `algorithm=ddmin` to the one necessary intervention in 5 real runs against the live stand.
- A concurrent `POST /api/runs` while the stand is busy returns 409, not a second run.
- An invalid scenario (unknown action type) is rejected by `POST /api/scenarios` with 422 before any activity on the stand.
- Automated integration tests: `go test -tags=integration ./tests/integration/...` — 4/4 PASS at the time of the 14 November entry (on 18 November the base set is 5/5 PASS, plus new tests, see the 18 November update below).

This is a check of the implementation (the backend works as the contract describes), not a defence of the research hypotheses of tests/EVALUATION.md: the six-scenario comparison experiment DEMO-50 (3 algorithms x 10 trials x 6 scenarios = 180 trials) was run on 9 December 2026 and recorded in `tests/experiment/evidence/compare-s1-s6/`; `tests/results.csv` is its projection (see the DEMO-50 section below and `scripts/validate_package.py`, "Do not fabricate results"). The results and the campaign decisions were reviewed by the team on 11 December 2026. H1: no advantage of dependency_aware over ddmin is observed (the same number of runs and the same sets in all six scenarios), but the intended mechanism (ordering by observed links, ADR-005) is not implemented and was not evaluated. H2: the reproduction rate is 180/180 for all algorithms, which agrees with the hypothesis; no formal statistical test was done. NFR03 (30/30 on S1) is recorded separately, in the DEMO-43 section.

The web UI (React+TypeScript+Vite) is implemented in `src/web` and checked the same way — by a real run in a browser against the live stand (main path: load scenario → run → timeline with `dropped`/`parent_event_id` → reduce → export; unhappy paths: invalid scenario, STAND_BUSY 409). This check found and fixed a real defect of the API contract: `POST /api/runs` did not distinguish a missing `active_intervention_ids` field from an explicit empty list, so a run with zero active interventions could not be requested (needed for the comparison with a fixed version, FR11). Fixed in `src/controller/api.go`; the regression is covered by `TestZeroActiveInterventions_RunsCleanBaseline`. The 390 px mobile layout and a real UX pilot with participants (docs/08-ux.md) were not checked.

## Update: 18 November 2026 — DEMO-52 (runner / oracle / reducer: FR02, FR06, FR08, FR09, NFR06)

Environment: a real Docker Compose stand on one machine; Go 1.27 locally and golang:1.25 in the image. This is a check of the implementation on the demo stand, not the experiment of tests/EVALUATION.md. At the time the code had not been reviewed by Aldiyar, Askhat or the supervisor; interviews and supervisor feedback had not taken place and were not recorded.

### What was run

- Before the changes: `go build` and `go vet` clean, unit tests ok, integration 5/5 PASS.
- After the changes: `go test -count=1 ./...` — all packages ok; `go test -race -count=3` — clean; `go test -tags=integration -count=1 ./tests/integration/...` — the 5 earlier tests and the new ones from `tests/integration/acceptance_test.go` PASS (about 32 s).
- New top-level unit tests: reducer 27 (33 in total), controller 23 (the package had no tests before; in-memory fakes of the store, runner, oracle, proxy and SUT), oracle 2, proxy 2 new (8 in total). 66 top-level tests in these four packages; the unit run was repeated in the environment while preparing this entry and matched.
- New integration tests (against the live stand): `TestOracle_ClassifiesOutcomes` (4 subtests), `TestReduction_AllAlgorithms_ConfirmedBudgetedRepeatable` (2 scenarios × 3 algorithms), `TestCancel_RunAndReduction` (3 subtests), `TestReset_ClearsPreviousRunState` (checked through `docker compose exec psql`), `TestReduce_UnknownAlgorithmRejected`.
- Mutation check: 15 mutations on a separate copy of the code, all "killed" by the new tests. Some "kills" may have been compile errors rather than test failures; this is not a full mutation score.

### Three defects reproduced on an untouched stand before the fix

1. R3: a second `POST /api/runs/{id}/reduce` on the same run returned 500 `illegal transition COMPLETED -> RESETTING` (candidate IDs repeated and reused a terminal state). Fixed: unique candidate IDs `<run>-<reduction>-c<N>`; reducing the same run again now works (checked live).
2. O1: a scenario with `http_error 503` on both payment attempts (no payment ever created) was classified as ORIGINAL_FAILURE. Fixed: the oracle distinguishes `duplicate` (count > 1 → ORIGINAL_FAILURE) from `missing` (count = 0 → OTHER_FAILURE).
3. O3: a selector that never fires (attempt 5) gave PASS. Fixed: the proxy returns how many times each intervention fired; if the match count is != 1 the outcome is INAPPLICABLE.

### What changed in behaviour (verifiable in the code)

- Classification (`classify`, src/controller/orchestrator.go): TIMEOUT > INAPPLICABLE > ORIGINAL_FAILURE > OTHER_FAILURE > PASS. The checkout timeout is 15 s; orders now passes the request context, so an interrupted checkout stops retrying.
- Runner: the seed file hash is checked before every Reset; after the commit the row counts of the three tables are compared with the state inside the transaction; any Reset error aborts the run before the proxy is activated and before checkout (INFRA_ERROR, not a verdict about the application).
- Reducer: the original full set is confirmed 3/3 (1 trial + 3 confirmation runs); every accepted candidate is confirmed 3/3, an unstable one is rejected and marked Unstable; the last confirmed set is always returned; the budget is charged for every execution, including confirmations and the empty-set check; cache hits are free (`cache_hits`); `Budget.Clamp` caps at 100 runs / 10 minutes; the first limit reached gives `BUDGET_EXHAUSTED_RUNS` or `BUDGET_EXHAUSTED_SECONDS` (an execution interrupted by the deadline counts as a budget stop, not an infra error); the empty set is checked before a result is declared minimal; candidate validity (the scenario's `depends_on`) is the same for ddmin, sequential and dependency_aware, dependency_aware differs only in order; sequential repeats passes until a fixed point; on an infra error or cancellation a partial result (`INFRA_ERROR` / `CANCELLED`) is returned, not discarded.
- Cancel (FR09): `POST /api/runs/{id}/cancel` also stops a reduction in progress (stop_reason `CANCELLED`, the last confirmed set is kept, the parent run is not changed); for a finished run it returns 200 `{"status":"not_running","state":...}` instead of a false confirmation.
- API: the `reduce` response contains `reduction_id, run_id, state, confirmed, one_minimal, unstable, runs_used, max_runs, max_seconds, confirmation_runs, cache_hits, skipped_invalid, stop_reason, error?, duration_ms` (a superset of the previous fields; the web UI did not change and stays compatible); unknown algorithm → 422 `UNKNOWN_ALGORITHM`; new `GET /api/reductions/{id}`; a new `reductions` table in deploy/sql/metadata_schema.sql, created idempotently by `store.EnsureSchema` at controller start (so existing volumes work).

### Results on the live stand (18 November 2026)

- `config/scenario.example.json`: ORIGINAL_FAILURE; the payments table has two `succeeded` rows for the order; check: expected 1, actual 2; proxy journal: attempt 1 forwarded 200, then fault/dropped (action fault-1), attempt 2 forwarded. Reduction: ddmin `runs_used=5` (1 trial + 3 confirmations of the full set + 1 empty-set check → PASS), accepted [fault-1], minimal; sequential 5, dependency_aware 5; the reduced set reproduces 3/3.
- `config/scenarios/multi-fault-demo.json`: ORIGINAL_FAILURE with both interventions; ddmin `runs_used=9` (4 for the full set, chunk [fault-1] 1+3, empty-set check → PASS), accepted [fault-1], decoy dropped; sequential 10, dependency_aware 9; the reduced set reproduces 3/3 ORIGINAL_FAILURE; reducing the same run again works.
- NFR06: scenario budget `runs=3` → stop `BUDGET_EXHAUSTED_RUNS` at `runs_used=3/3`, `confirmed=false`, full set kept; `seconds=4` → `BUDGET_EXHAUSTED_SECONDS` after 4.011 s. The 100 runs / 10 minutes cap was not reached live (checked only by unit tests through `Clamp`).
- FR09: a running run → CANCELLED without an outcome; a reduction cancelled in the middle of a candidate → stop_reason `CANCELLED`, the parent run stays ORIGINAL_FAILURE, the stand is usable for the next run.

These are results of single runs on the demo stand, not a series of trials with confidence intervals; `tests/results.csv` still contains only the header.

### Acceptance table

| Requirement | Where implemented | How checked | Result |
|---|---|---|---|
| FR02 Stand reset | src/runner/runner.go (`Reset`), src/controller/orchestrator.go (`executeOnce`) | Unit: a Reset error aborts the run before proxy/checkout (`TestExecuteOnce_ResetFailure_NothingElseRuns_FR02`). Live: `TestReset_ClearsPreviousRunState`. There is no separate automated test for a replaced seed file or for the row-count check: checked by reading the code and indirectly by successful runs. *(Since 3 December: replacing and deleting the seed file are covered by `src/runner/runner_test.go`, the live test is extended; isolation from late writes of the previous run is not guaranteed — a separate blocker, see DEMO-64 below. Since 7 December fixed in DEMO-74: run fence in the test-app DB and a safe end of a run, see the DEMO-74 section.)* | PASS with limitations: the reset is an SQL TRUNCATE of three tables, not a volume re-creation; `deploy/sql/seed.sql` is deliberately empty, so "restoring the seed" = empty tables |
| FR06 Oracle | src/oracle/oracle.go, `classify` in orchestrator.go | Unit: oracle 2 (since 28 November 2026 — 6, the query path is covered in isolation, see the DEMO-55 section below), controller (`TestClassify*`, an oracle infra error is not a verdict). Live: `TestOracle_ClassifiesOutcomes` — double payment → ORIGINAL_FAILURE (expected 1, actual 2), no payment created → OTHER_FAILURE, no fault → PASS, selector did not fire → INAPPLICABLE. TIMEOUT checked only by unit tests. *Since 8 December 2026: TIMEOUT triggered live (`TestFR06_LiveTimeout`, CLI subtest `TIMEOUT exits 12`), see the DEMO-63 section.* | PASS for PASS / ORIGINAL_FAILURE / OTHER_FAILURE / INAPPLICABLE; TIMEOUT unit only (not triggered live: the orders demo client cuts the call after 3 s → 502 → OTHER_FAILURE; a live 15 s needs another SUT). *Since DEMO-63 — PASS for TIMEOUT live too, on the ordinary demo SUT.* |
| FR08 Reduction | src/reducer/*.go, `Reduce` in orchestrator.go | Unit: reducer 33, controller `TestReduce_*`. Live: 2 scenarios × 3 algorithms (`TestReduction_AllAlgorithms_ConfirmedBudgetedRepeatable`), reduced set 3/3. | PASS on two demo scenarios. "Minimal" = 1-minimal with respect to the valid candidates, the checked conditions and the empty set, not a global minimum; 3/3 does not prove determinism. The comparison experiment of tests/EVALUATION.md was not run at the time |
| FR09 Cancellation | `Cancel` in orchestrator.go, `cancelRun` in api.go | Unit: `TestExecuteRun_CancelWhileSUTBlocks_*`, `TestReduce_CancelDuringReduce_*`. Live: `TestCancel_RunAndReduction` (3 subtests). | PASS: CANCELLED, not PASS; no new candidates start; the stand is released |
| NFR06 Budget | `Budget.Clamp`, `session.execute` in src/reducer/reducer.go | Unit: budget including confirmations, `Clamp` to 100 / 10 min (`TestReduce_BudgetClampedTo100RunsAnd600Seconds`). Live: scenario budget `runs=3` and `seconds=4` (results above). | PASS for the run and second limits with small scenario budgets; the 100 / 10 min cap itself was not reached live |

### Known limitations

1. TIMEOUT checked only by unit tests; the live 15-second timeout was not triggered. *Removed in DEMO-63 (8 December 2026).*
2. The `runs.runs_consumed` column is not used (the budget is in `reductions`). The `candidates.accepted` / `confirmations` verdicts are written at the end of the reduction (see the addendum below); if the process crashes in the middle of a reduction they are not saved.
3. `deploy/sql/seed.sql` is deliberately empty; `seed_hash` in both required scenarios is the placeholder `TO_BE_COMPUTED` and is not compared with the runner's `SeedHash` (FR07 was out of scope of this task). *(Outdated since 3 December: FR07 pins `seed_hash` at import and rejects a mismatch with 409; see DEMO-64 below.)* The field `"kind": "example-not-executable"` in the scenarios was not changed, although they are executed.
4. The reset is an SQL truncate of its three tables, not a Docker volume re-creation (as before).
5. 1-minimal refers only to the valid candidates, the checked conditions and the empty set; no global minimum is claimed. A 3/3 confirmation does not prove determinism.
6. One process, one run at a time; dependency_aware uses only `LeafFirstOrder` for the order.
7. The web UI did not change: the new response fields are not shown, and `explainStopReason` may have no text for the `INFRA_ERROR` stop_reason.
8. On macOS, reach the controller at `127.0.0.1`, not `localhost` (AirPlay listens on :7000 over IPv6/wildcard).
9. The mutation check and the live runs were done in one environment; this is not the full experiment of tests/EVALUATION.md.
10. `Options.Valid` is not applied to the full set (it comes from an already validated scenario).

### Addendum 18 November 2026: fixes after the external review

The external review of the branch found real defects in the new code; they are fixed and covered by tests:
- The controller no longer exits if the metadata DB does not accept TCP connections yet at start: `EnsureSchema` is retried up to 30 times with a 1 s pause.
- Two interventions with the same selector are rejected at scenario import (ambiguous match, FR03); before, one of them was silently overwritten in the proxy and the whole run gave INAPPLICABLE.
- A proxy answer to deactivate without the `fired` counters (incompatible build) is now INFRA_ERROR, not an INAPPLICABLE verdict.
- `POST /api/runs` with an unknown ID in `active_intervention_ids` → 422 `UNKNOWN_INTERVENTION`.
- FR09: the cancel function is registered synchronously (`StartRun`) before the 202 answer, so a cancel right after the start is not lost.
- Writing a candidate's state after execution is time-bounded (10 s) and independent of context cancellation, but can no longer hold the stand forever; creating the candidate row follows the reduction context.
- New tests: `src/controller/review_fixes_test.go`, `internal/schema/selector_dup_test.go`, two integration tests; the unit run with `-race` and the integration set (12 top-level tests) PASS on the rebuilt stand.

The last review remark (the `candidates.accepted` / `confirmations` columns) was fixed separately, see the next addendum.

### Addendum 18 November 2026: persisting `candidates.accepted` / `confirmations`

The columns are in the metadata schema (the "candidate" entity in docs/07-architecture.md) but were always written as false / 0 and never read. Now the reducer returns `Result.Decisions` (a verdict for every candidate that reproduced the failure on its screening run, including the original set), and the controller writes it into the row of that set's screening run (`store.SetCandidateDecision`). Semantics: `accepted=true, confirmations=3` — confirmed 3/3; `accepted=false, confirmations=k` (k = 0–2) — the candidate is unstable or the stop came in the middle of the confirmation; confirmation rows and candidates that did not reproduce the failure stay false/0.

Checked on real PostgreSQL (multi-fault-demo, ddmin, 9 executions): rows #1 (full set) and #5 (`["fault-1"]`) — `accepted=t, confirmations=3`; the other 7 rows (3 confirmations of the full set, 3 confirmations of `["fault-1"]`, the empty-set check → PASS) — `f/0`. With budget `runs=6` the `["fault-1"]` row is `accepted=f, confirmations=1`, and the reducer kept the fully confirmed original set (`confirmed=true`, `BUDGET_EXHAUSTED_RUNS`). Automated: unit tests `src/reducer/decisions_test.go` (4), `TestReduce_PersistsCandidateDecisions` and the integration test `TestReduction_PersistsCandidateAcceptanceInPostgres` (queries the table directly through `psql`: row count = `runs_used`, exactly 2 accepted rows, `SUM(confirmations)` = `confirmation_runs`, the last accepted set = the reduction result).

Limitation: the verdicts are written once at the end of the reduction; if the controller process crashes in the middle of a reduction, the rows stay false/0 and the `reductions` row stays RUNNING.

## Update: 28 November 2026 — DEMO-55 (oracle: isolated unit tests, FR06)

Environment: macOS, Go 1.27.4 locally, Docker Compose v5.6.1. This is a check of the implementation on the demo stand, not the experiment of tests/EVALUATION.md. At the time the code had not been reviewed by Aldiyar, Askhat or the supervisor.

### What changed

- `src/oracle/oracle.go`: the `Oracle` field is now a narrow unexported interface `rowQuerier` (only `QueryRow`); `*pgxpool.Pool` satisfies it, which is checked at compile time. `New(*pgxpool.Pool)`, `Check`, `EvaluatePaymentExactlyOnce`, the SQL text and the semantics did not change; no new dependencies.
- `src/oracle/oracle_query_test.go`: 4 new top-level tests (6 in the package). They go through `Check` → `paymentExactlyOnce` → `QueryRow`/`Scan` with an in-memory fake; neither PostgreSQL nor Docker is needed.
  - count 0 / 1 / 2 / 5 → `missing` / PASS / `duplicate`, expected `1`, actual = count.
  - Query: table `payments`, both conditions `order_id = $1` and `status = 'succeeded'` joined with AND; the only parameter is order_id, it is not interpolated into the SQL text; the caller's context is passed to the query. The SQL comparison ignores whitespace and line breaks, keyword case and the order of the two conditions, but not the meaning: `TestSucceededPaymentsQueryMatcher` pins what is accepted (reformatting) and what is rejected (no filter, OR, `!=`, another literal, table or parameter).
  - A query or scan error, `pgx.ErrNoRows`, cancellation, deadline, an error after a partially written value → `infra_error=true`, `violated=false`, no kind, expected or actual; the error wraps the cause (`errors.Is`).

### What was run

- Coverage of `src/oracle` (`go test -coverprofile`, `go tool cover -func`): 57.1 % before the changes (`paymentExactlyOnce` 0 %), 100 % after.
- `go test -count=1 -v ./src/oracle/...`, `go test -race -count=1 ./src/oracle/...`, `go test -count=1 ./...`, `go vet ./...` — ok, clean.
- Mutation check on a copy of `oracle.go`: 9 mutations (status filter removed, OR instead of AND, another table, another parameter, order_id interpolated into the SQL text, error ignored, `%v` instead of `%w`, `context.Background()` instead of the caller's context, `Violated=true` on a DB error) — all caught by the new tests; a harmless reformatting of the SQL does not break the tests. This is not a full mutation score.
- Stand: `docker compose -f deploy/docker-compose.yml -f <override> up -d --build`, images rebuilt (the controller contains the change). Port 7000 on macOS is taken by AirPlay, so the controller is published on `127.0.0.1:7100` by a local override outside the repository (`ports: !override ["127.0.0.1:7100:7000"]`). The integration tests hard-code `127.0.0.1:7000`, so their binary (`go test -c -tags=integration`, linux) was run in a container in the controller's network namespace (`--network container:reproservice-controller-1`).
  - Oracle tests: `TestOracle_ClassifiesOutcomes` (4 subtests: double payment → ORIGINAL_FAILURE with expected 1 / actual 2, no payment created → OTHER_FAILURE, no fault → PASS, selector did not fire → INAPPLICABLE), `TestDoublePaymentScenario_ReproducesAndReduces`, `TestZeroActiveInterventions_RunsCleanBaseline` — PASS.
  - The whole integration set: 11 PASS, 2 SKIP (`TestReset_ClearsPreviousRunState`, `TestReduction_PersistsCandidateAcceptanceInPostgres`: the container has no docker CLI for `docker compose exec`); these two tests were not checked in this run.

### Limitations

1. The fake mimics pgx (the error comes from `Scan`) but is not pgx; only the integration tests confirm the SQL against the real schema.
2. There is no single unit test "real Oracle + orchestrator": the oracle tests pin the shape of the result on a DB error, and `TestExecuteOnce_OracleInfraErrorAndOracleErrorAreErrorsNotOutcomes_FR06` pins that this shape becomes a run error, not an outcome.
3. The integration run is a single one, on one machine; a DB error on the live stand (stopping PostgreSQL in the middle of a check) was not triggered.

## Update: 1 December 2026 — DEMO-50, stage 1 (experiment environment and infrastructure)

This is a check of the experiment infrastructure on **debug** scenarios, not the experiment of tests/EVALUATION.md: none of the six evaluation scenarios was run, `tests/results.csv` still contains only the header. At the time the code had not been reviewed by Aldiyar, Askhat or the supervisor.

### Environment

macOS 26.6.2, Apple M3 (8 cores, 8 GB), Go 1.27.4 locally and golang:1.25 in the image, Docker 29.9.2 / Compose 5.6.1 (Docker VM: 8 CPU, 3.8 GiB). The containers have no CPU/memory limits (cgroup `max`); this is written into the campaign manifest. Port 7000 is taken by AirPlay (ControlCenter), so the controller is published on `127.0.0.1:7100` through the optional override `deploy/compose.local-port.yml`. The machine ran on battery; long runs need mains power.

### What was added

- `tests/experiment/`: the experiment harness (Go, standard library and `internal/schema` only) and a README with instructions.
  - It uses only the controller's public API and a read-only `psql` session.
  - A trace of every attempt: append-only, with fsync.
  - Resume without repeating finished trials.
  - debug / pilot / official modes with different admission rules and separate directories.
  - Before every trial it checks the controller identity, the container and image IDs, the seed hash (repository file = file in the container = line in the controller log) and the Git commit.
  - Subcommands `verify` (integrity) and `csv` (a derived view, not `tests/results.csv`).
- `deploy/Dockerfile.go-service`, `deploy/docker-compose.yml`: the label `org.opencontainers.image.revision` from the build argument `SOURCE_REVISION` (default `unknown`). The services' behaviour does not change. pilot/official accept only images built from the recorded commit on a clean tree.
- `.gitignore`: `tests/experiment/out/debug/`; `.dockerignore`: `tests/experiment/out`.

### Cross-check before the commit: found and fixed

Every fix is covered by a regression test (`tests/experiment/review_regression_test.go`, `lock_unix_test.go`, `store_test.go`). Three tests were checked by reverting the corresponding fix: without it the test fails.

| Severity | Defect | Fix |
|---|---|---|
| High | The recorded commit was not linked to the running images in any way | A revision label in the images; an `image_provenance` status in every record; pilot/official require `match` |
| High | Creating a campaign with the same name again on the same stand gave `DUPLICATE_REQUEST` in all trials: the idempotency keys were the same. Reproduced live. | A random `campaign_uid` in the keys |
| High | The lock was only on the campaign directory: two campaigns could work with one stand at the same time | A stand lock (`flock`) |
| Medium | After SIGKILL a stale lock remained and had to be removed by hand. Observed live. | `flock`: the kernel releases the lock when the process dies |
| Medium | Requests other than `/reduce` had no timeout: a hung controller hung the harness without a record | A 30 s timeout per request |
| Medium | A reduction with `stop_reason` INFRA_ERROR/CANCELLED was recorded as a finished trial | INFRA_ERROR status (`REDUCER_INFRA_ERROR` / `REDUCTION_CANCELLED`), the data is kept |
| Medium | The behaviour when the parent run does not reproduce was a hidden default | A required `parent_not_reproduced` parameter (`reduce` / `record_only`) that is part of the campaign identity |
| Medium | Zeros instead of "not measured": skipped replay counters, median and maximum without executions | `null` values |
| Medium | An `out_dir` outside the repository broke `git status`; running from a subdirectory checked only part of the tree for cleanliness | Run only from the repository root; the output directory is excluded only if it is inside the repository |
| Medium | Re-creating a container with the same image in the middle of a campaign was not detected | Container IDs are part of the environment fingerprint |
| Medium | An interrupted harness left a run executing on the stand | The run is cancelled on interruption |
| Medium | A new attempt number could equal that of an attempt whose `trial_start` line was cut off by a crash, and overwrite its raw files | The number is chosen with the existing directories in mind |
| Medium | Timeouts were not recorded | Recorded in every session and trial record |
| Low | Duplicated dry-run logic; a second Ctrl-C did not end the process; truncated lines were silently skipped on resume; unfinished attempts were only counted | A shared `inspect` function; a second signal ends the process; a warning on resume; `verify` lists unfinished attempts |

### What was run

- `go vet ./...`, `git diff --check`: clean.
- `gofmt -l`: the harness files are formatted. Six files that existed before this branch (`internal/schema/run.go`, `internal/schema/scenario.go`, `src/controller/api.go`, `src/proxy/main.go`, `src/reducer/reducer.go`, `src/runner/runner.go`) are not formatted; they were not changed.
- `go test -count=1 ./tests/experiment/...` and `-race`: ok, 61 top-level tests. Package coverage: 70.5 % before the cross-check, 73.8 % after. The docker and CLI wrappers are not covered by unit tests; the live run checks them.
- `go test -count=1 ./...`: all packages ok.
- The stand was rebuilt with `SOURCE_REVISION=$(go run ./tests/experiment revision)`. The tree was not committed, so all 5 built images are labelled `17e963f…-dirty` and the harness reports the provenance "built from a dirty tree". pilot/official would not admit such a stand.
- Live run, debug campaign `debug-smoke`: 2 debug scenarios × ddmin / dependency_aware × 2 trials, 3 replays of the reduced set each.
  - A second harness with another campaign on the same stand was rejected by the stand lock.
  - SIGKILL in the middle of a reduction: the controller recorded that reduction as CANCELLED after 1 execution. An immediate resume worked without manual cleanup (the lock files stayed on disk but do not get in the way), the trial was restarted as attempt 2.
  - `verify`: 8/8 finished, 9 attempts, integrity OK, the killed attempt is listed together with its raw files.
  - In all records the number of executions in the metadata DB equals `runs_used`, the saved reduction record equals the `/reduce` answer, no warnings.
  - A scenario without a failure: `ORIGINAL_NOT_REPRODUCED`, the final size and the replay counters are `null`.
  - Re-creation of the proxy container (same image) was detected: resume rejected (exit 2).
- Integration set (`-tags=integration`): the linux binary was run in a `docker:cli` container in the controller's network namespace, with the Docker socket. **13/13 PASS, 0 SKIP**, including the two tests skipped in DEMO-55.
- An observation, not an experiment result: on the debug scenarios one execution (reset + checkout + oracle) took about 15–50 ms, a trial about 0.3–1 s. Most of a trial's time goes to the environment checks before it.

### Limitations

1. Provenance relies on a label set at build time. A manual build with a wrong `SOURCE_REVISION` is not detected; `revision` and the README give the right command.
2. The stand lock works only between harness processes. The web UI and the integration tests can take the stand; this shows in `stand_busy_retries` or leads to `INFRA_ERROR STAND_BUSY`.
3. The reset time is not measured separately (null). Only the time of a whole execution is available.
4. Peak loads and long campaigns were not checked. Battery power and background processes are recorded but not controlled.
5. The case where all images are labelled exactly with the commit (`match`) was checked only by unit tests: the tree was not committed.

### Decisions awaiting the team

- ADR-005: implementing the ordering by observed links (a separate task) or rewording H1.
- 120 or 180 trials.
- Replay policy (`per_trial` / `per_accepted_set`).
- `parent_not_reproduced`.
- Mapping of the records to the `tests/results.csv` columns.
- The `scripts/validate_package.py` rule.
- Measuring the reset.
- Final definitions of the six scenarios, including SUT/oracle changes for S2/S3.

*Status on 11 December 2026: the choices made in the official campaign (180 trials, `per_accepted_set` replays, `parent_not_reproduced=record_only`, the `tests/results.csv` mapping, the S1–S6 definitions) were reviewed and accepted by the team. The ADR-005 ordering is still not implemented, so H1 is reported as untested for that mechanism.*

## Update: 2 December 2026 — DEMO-40 (FR14, TC-FR14: CLI for CI)

`reprocli` (`src/cli/`) runs one scenario through the controller's public API and exits with a code that distinguishes PASS, an invariant violation and an infrastructure error. The controller, reducer, oracle, SUT, experiment harness, scenarios and `tests/results.csv` did not change. At the time the code had not been reviewed by Aldiyar, Askhat or the supervisor and the changes were not committed.

### Environment

macOS 26.6.2, Apple M3 (8 cores, 8 GB), Go 1.27.4, Docker 29.9.2 / Compose 5.6.1 (Docker VM: 8 CPU, 3.8 GiB), battery power. The stand was rebuilt with `SOURCE_REVISION=$(go run ./tests/experiment revision)` and the override `deploy/compose.local-port.yml` (controller on `127.0.0.1:7100`; `:7000` is taken by AirPlay and answers 403). The tree was not committed, so all 5 built images are labelled `e2e93d4…-dirty`; this is not clean-commit provenance. Before the run: `/healthz` 200, unknown run → `404 RUN_NOT_FOUND` with correlation_id, the seed hash in the controller log matches `deploy/sql/seed.sql`, no harness processes, the only lock file (`out/debug/debug-smoke/.lock`) is not held by anyone.

### Exit-code contract

0 PASS · 10 ORIGINAL_FAILURE · 11 OTHER_FAILURE · 12 TIMEOUT · 13 INAPPLICABLE · 14 CANCELLED (external cancel) · 20 INFRA_ERROR · 21 controller/transport/protocol error · 22 CLI `-timeout` expired · 64 argument error · 65 invalid scenario · 130 SIGINT/SIGTERM. Codes 1 and 2 are not used (`go run` turns any non-zero code into 1, a Go panic gives 2). Details, the JSON result and the cancel semantics: `src/cli/README.md`.

### Cross-check before the commit: found and fixed

| Severity | Finding | Fix and regression test |
|---|---|---|
| High | The live external-cancel subtest sent `cancel` through `postJSON`, whose address is hard-coded to `:7000`; on macOS that is AirPlay | The cancel goes to `REPRO_CONTROLLER_URL`; the subtest passes live |
| Medium | A signal that arrived while the verdict response was in flight gave the verdict, not 130; in the waiting window after a cancel it gave 130 | The interruption is checked before the response is classified; `TestPoll_InterruptWinsOverInFlightVerdict` |
| Medium | A 202/200 with an unusable body on `POST /api/runs` (the run was probably created) was not retried: the CLI exited with 21 and the run kept running without an ID | Such an answer is treated as ambiguous and retried with the same key; subtests `202 without run id is recovered as a replay`, `persistently malformed creation response` |
| Medium | Waiting for the terminal state after a cancel polled at `-poll-interval`; with an interval ≥ 20 s the terminal state was not observed | In that window the interval is at most 250 ms; `TestRun_GraceWindowPollingIsCappedWithLongPollInterval` |
| Medium | Deadline tests with a `-timeout` of 100–150 ms dereferenced `Cancel` without a check; under load the deadline could come before the run was created and crash the whole test binary | A 400 ms deadline and `mustCancel` with a clear error |
| Medium | The live INFRA_ERROR test registered the restore of inventory after `stop` and did not check whose container it was | The restore is registered before `stop`; the label `com.docker.compose.project=reproservice` is checked |

Each of the three code regression tests (M1–M3) fails if the corresponding fragment of the old `run.go` is put back (checked with `go test -overlay`, the repository was not changed) and passes with the fix.

Not fixed (low severity, described in `src/cli/README.md`): a signal during the cleanup after a deadline does not change the result 22; a second signal exactly while the JSON is written can cut the line; `encoding/json` matches fields case-insensitively.

### What was run

- `gofmt -l` on the changed Go files: clean. `go build ./...`, `go vet ./...`, `go vet -tags=integration ./tests/integration/...`, `git diff --check`: clean.
- `go test -count=1 -v ./src/cli/...`: 34 top-level tests and 108 subtests PASS, 0 FAIL, 0 SKIP. `-race`: ok.
- Process level: the built binary in a directory outside the repository; the real OS exit code equals `exit_code` in the JSON for all 12 codes (130 with real SIGINT and SIGTERM). A second signal ends the process at once, without JSON. `go run` does turn code 10 into 1.
- Coverage of `src/cli`: 94.6 % before the cross-check, 94.7 % after. `main()` and the `run()` wrapper execute only inside the binary in the process tests and are not in the coverage.
- `go test -count=1 ./...` and `go test -race -count=1 ./...`: all packages ok.

### Live check of TC-FR14 (built binary, stand on 127.0.0.1:7100)

| Case | `$?` | `result` in JSON | Run state |
|---|---|---|---|
| `config/scenario.example.json` | 10 | VIOLATION | COMPLETED / ORIGINAL_FAILURE (expected 1, actual 2) |
| 50 ms delay on inventory | 0 | PASS | COMPLETED / PASS |
| `http_error 503` on payment attempts 1 and 2 | 11 | OTHER_FAILURE | COMPLETED / OTHER_FAILURE |
| selector with attempt 7 | 13 | INAPPLICABLE | COMPLETED / INAPPLICABLE |
| external `POST …/cancel` during the run | 14 | CANCELLED | CANCELLED, `cancel: null` (the CLI did not cancel) |
| port 1 (nobody listening) | 21 | CONTROLLER_ERROR | — |
| `127.0.0.1:7000` (AirPlay, 403) | 21 | CONTROLLER_ERROR | — (nothing loaded) |
| `-timeout 1s`, 2.5 s delay | 22 | WAIT_TIMEOUT | CANCELLED, `cancel_requested`, terminal state confirmed |
| invalid scenario | 65 | INVALID_SCENARIO | — (no requests to the stand) |
| `reprocli run` without flags | 64 | USAGE_ERROR | — |
| SIGINT during the run | 130 | INTERRUPTED | CANCELLED, `cancel_requested`, confirmed |
| inventory stopped (`REPRO_CLI_DISRUPTIVE=1`) | 20 | INFRA_ERROR | INFRA_ERROR: `reset failed: … health check failed for http://inventory:8083/healthz` |

- After 22, 130, an external cancel and INFRA_ERROR the next ordinary run gave PASS. In all cases stdout contained exactly one JSON line, and its `exit_code` equalled the process code.
- Busy stand: a second CLI started during the first run got 409 STAND_BUSY, waited for the release and ended with PASS; the first one also PASS.
- INFRA_ERROR: only the `reproservice-inventory-1` container was stopped (project label checked), the same container was then started again (not re-created, 0 restarts), the control run afterwards was PASS. No volumes were removed, no other containers were touched.
- **TIMEOUT (12) cannot be reproduced live without changing the SUT**: orders limits each payments call to 3 s and makes at most 2 attempts, which is less than the controller's 15-second checkout timeout. Code 12 was checked only with a fake controller and at the process level; the live subtest is marked SKIP with this reason. *Since DEMO-63 the subtest runs live (exit 12), the SKIP is removed.*

### The whole integration set

- Existing tests (address hard-coded to `:7000`): a linux/arm64 binary in a `docker:cli` container in the controller's network namespace, with the Docker socket, with `-test.skip 'TestCLI_'`: **13/13 PASS, 0 FAIL, 0 SKIP** (plus 13 subtests PASS), including the two tests with `docker compose exec`.
- CLI tests on the host (`REPRO_CONTROLLER_URL=http://127.0.0.1:7100`, `REPRO_CLI_DISRUPTIVE=1`): **2/2 PASS**; subtests 10 PASS, 0 FAIL, 1 SKIP (TIMEOUT, see above).
- Total: 15 top-level tests PASS, 0 FAIL, 0 SKIP; one subtest SKIP.

### Limitations

1. TIMEOUT (12) not checked live (see above). *Removed in DEMO-63.*
2. If a signal or deadline comes while `POST /api/runs` is in flight, the run may exist without an ID known to the CLI; the CLI warns and names the idempotency key but cannot cancel such a run.
3. If the controller process crashes in the middle of a run, the run stays non-terminal in the metadata DB; the CLI can only exit on timeout (22). This is a property of the controller.
4. The cleanup after a deadline adds up to ~25 s to `-timeout`.
5. The "busy stand" subtest depends on timing: both CLIs must pass, but the fact that the second one really got 409 is only logged (in this run it did).
6. There is no CI workflow in the repository (decision D5); a call example is in `src/cli/README.md`.
7. The stand images are labelled `-dirty`: the check was done on an uncommitted tree.

## Update: 3 December 2026 — proxy, environment, isolation, overhead (FR04, FR05, FR07, NFR01, NFR02, NFR04)

**Environment:**
- Windows 11 Pro, Intel Core Ultra 5 125H, 15.4 GB RAM;
- Docker Desktop, Docker Engine 29.4.3, Docker Compose v5.1.3;
- Go 1.25.4 on the host, Node 16.20.2.

This is a check of the implementation on the demo stand, not the experiment of tests/EVALUATION.md. At the time the code had not been reviewed by Aldiyar, Askhat or the supervisor.

### What changed

- **NFR02, defect.** The proxy replaced `Authorization` and `Cookie` with `[redacted]` in the request that went to the service itself. The services received broken headers, and there was nothing to mask in the journal: headers are not written to events. The masking was removed. Secrets do not reach the journal by construction: `schema.Event` has no header fields and the proxy does not log them.
- **FR04, gap in the journal.** A delay was recorded as an ordinary `forwarded` event without an `action_id`, so the journal did not show that we injected the delay. Now the event has an `action_id` and `result: "faulted"`.
- **FR07, done.**
  - The environment is pinned at scenario import: the seed file hash, the compose profile, the image IDs if known, and the 15 s checkout timeout. The placeholder `TO_BE_COMPUTED` means "take it from the stand".
  - If explicit values do not match the stand, the import is rejected with 409 `ENVIRONMENT_MISMATCH` and a list of differences.
  - Running and reducing a version that no longer matches the stand are blocked too (409) until a new version is created with `?repin=true`.
- **NFR01.**
  - The `repro-net` network is declared `internal`. Only the controller goes out, through a separate `repro-edge` network, still on `127.0.0.1:7000`.
  - The list of API endpoints is defined by one table and pinned by a test.
- **NFR04.** The `tests/overhead` tool was added and the first measurement was made.

### What was run

- **Unit tests:** `go test -count=1 ./...` — all packages ok. New tests:
  - proxy (`handler_test.go`): 5 tests;
  - controller: `environment_test.go` — 5 tests, including `TestPinEnvironment` with 11 cases; `routes_test.go` — 1 test;
  - `tests/overhead`: 3 tests.
  - The new tests first failed on the old code: `[redacted]` headers, a delay event without `action_id`, undefined FR07 functions, the test network reaching the internet.
- **Integration tests:** `go test -tags=integration -count=1 ./tests/integration/...` on a stand started through `scripts/stand-up.sh` with image IDs. 16 tests PASS, including the new ones:
  - `TestEnvironment_PinsOnImportAndBlocksMismatch`: importing the example → 200; a foreign `seed_hash` → 409 with both hashes; `?repin=true` → 200; run → COMPLETED.
  - `TestIsolation_TestNetworkHasNoExternalRoute`: a container in `repro-net` cannot reach `http://1.1.1.1`, and in the default `bridge` network it can. Before the change the test failed.
  - **`TestCLI_FR14_ExitCodesAgainstStand` did not pass** (FR14, Aldiyar). On Windows the test builds the `reprocli` binary without the `.exe` extension and does not find it. The cause is the test's portability, not the changes of this update; on macOS the same test passed on 2 December (see above).
- **CORS:** a request from origin `http://localhost:5173` to `127.0.0.1:7000` after the network isolation. The preflight gives 204 with `Access-Control-Allow-Origin`, the scenario import gives 200.

### NFR04: measurement result (one run, 3 December 2026)

File: `tests/overhead/reports/report-2026-12-03.json`.
- **Conditions:** 100 requests/s per path for 60 s after a 5 s warm-up, `payments /healthz` directly and through the proxy. No active run; the proxy event is sent to the controller. The tool runs in a container in the stand's network.

| Path | N | p50, ms | p95, ms | p99, ms | Errors |
|---|---|---|---|---|---|
| direct | 6000 | 1.048 | 1.570 | 2.242 | 0 |
| through the proxy | 6000 | 5.325 | 7.472 | 9.532 | 0 |

Added p95 latency (difference of p95) — **5.9 ms against a target of ≤ 20 ms**.

Limitations:
- one machine and one 60-second window;
- `/healthz` is not a business endpoint;
- the Docker Desktop VM network layer is part of both paths;
- the difference of percentiles is measured, not a percentile of pairwise differences.

### Known limitations

1. Without `scripts/stand-up.sh` the controller does not know the image IDs and does not compare digests. The other FR07 fields (seed, profile, timeout) are always compared.
2. Versions saved before this change contain `TO_BE_COMPUTED` and are now blocked with 409. The scenario must be imported again (the UI does that).
3. After switching `repro-net` to `internal` on an already running stand, the `postgres-meta` container stayed without a DNS name until the stand was re-created with `docker compose down`. This was reproduced in this environment; the step is written in the README.
4. FR13: holding a request until its predecessor has run was implemented on 3 December, see the section below.
5. The web test suite does not run on Node 16.20.2: 36 tests fail with `ReferenceError: Response is not defined` before the first assertion; Node 18+ is needed. The web code did not change in this update.

## Update: 3 December 2026 — DEMO-64 (FR02: scope of the seed baseline)

Decision (option A): keep the empty deterministic baseline and describe its limits exactly. No demo data was added: the demo SUT does not read pre-existing rows, and new rows would change the seed hash and the environment identity of pinned versions. Detailed description: src/runner/README.md.

### What changed

- `deploy/sql/seed.sql` did not change byte for byte (SHA-256 `9298b7a32810489c93eacc86a2d57edfd7893d529cd6b115f579e0df88756ac9`). Schemas, SUT business logic, scenarios and their hashes, controller, oracle, reducer and experiment harness did not change.
- `src/runner/runner_test.go` (new, 5 tests, no PostgreSQL):
  - `SeedHash` equals the SHA-256 of the exact file bytes; files that differ only by a space give different hashes; the same for the shipped seed;
  - a missing seed file is an error of `New` (wrapped `fs.ErrNotExist`, text "read seed file");
  - a file changed after start is a `Reset` error "seed file changed since startup" before the DB is touched;
  - a file deleted after start is a `Reset` error (wrapped `fs.ErrNotExist`, "re-read seed file") before the DB is touched.
  - The runner is created with a nil pool, so any DB access would panic. Mutation check through `go test -overlay` without changing files: if the hash check is removed or the re-read error is ignored, the corresponding test fails.
- `TestReset_ClearsPreviousRunState` (tests/integration/acceptance_test.go) was extended:
  - run 1 (double payment): ORIGINAL_FAILURE, none of the three tables has rows that do not belong to run 1, counts `1,2,1`;
  - then, outside any run, foreign rows are inserted into each of the three tables and the order of run 1 is changed; each write is confirmed separately per table (`1,1,1,tampered`) so that the deletion check cannot pass vacuously;
  - runs 2 and 3 (no fault): each PASS, after each only the rows of that run, order `completed`, exactly one successful payment, counts `1,1,1` both times;
  - the `assertions` rows in the metadata DB match the rows (`2,true`, `1,false`, `1,false`), the three runs and the scenario version are present; the number of versions did not change, and runs and assertions grew by exactly 3.
  - psql errors are not ignored (`ON_ERROR_STOP`, the stderr text in the message); a foreign row is printed with its `order_id` and creation time. In the previous version of the test the psql results were ignored (`n, _ :=`).
  - The state before checkout cannot be observed from outside; the test checks its consequence: after a run the tables have no rows not created by that run. There is no claim that the tables are empty after a run.
- The integration API helpers take the controller address from `REPRO_CONTROLLER_URL` (default `http://127.0.0.1:7000`), like the CLI tests. Without this the set cannot run on macOS (AirPlay on :7000) on a stand with port 7100.
- Documentation: src/runner/README.md, README.md, docs/07-architecture.md (it used to say the volume is re-created), docs/ReproService_Report_EN.md.

### What was run offline

- `gofmt -l` on the changed Go files — empty; `go build ./...`, `go vet ./...`, `go vet -tags=integration ./tests/integration/...` — ok; the integration package compiles (`go test -tags=integration -c`, 18 top-level tests).
- `go test -count=1 ./src/runner/...` — 5/5 PASS; `go test -race -count=1 ./src/runner/...` — ok; `go test -count=1 ./...` — all packages ok.
- The existing tests of FR02 (`TestExecuteOnce_ResetFailure_NothingElseRuns_FR02`), FR07 (`TestPinEnvironment*`, `TestCompareEnvironment_*`, `TestRepinEnvironment_*`, `TestStandFromEnv`) and of the harness's scenario admission by seed hash (`TestScenarioAdmission`, `TestFingerprint_*`, `TestCompareFingerprint_*`) — PASS.
- `git diff --check` — clean.
- `scripts/validate_package.py` in the working directory fails on 13 third-party `src/web/node_modules/*/tsconfig.json` (JSON with comments, the directory is in .gitignore). This is an old problem unrelated to this task; the validator was not changed. On a copy of only the tracked and new files it passes (OK).

### Live check (3 December 2026)

Environment: macOS, Apple M3, Docker 29.9.2 / Docker Desktop (8 CPU, 3.8 GiB), Go 1.27.4.

- **Stand.**
  - Build: `SOURCE_REVISION=$(go run ./tests/experiment revision)` = `b38a564…-dirty` (tree not committed), compose `deploy/docker-compose.yml` + `deploy/compose.local-port.yml`, controller on `127.0.0.1:7100`.
  - `STAND_IMAGE_DIGESTS` was built the same way as in `scripts/stand-up.sh`, but with the override file; the value was checked inside the controller container (7 services).
  - No volumes were removed and `down` was not run: the anonymous volumes of both DBs were kept (same IDs), the metadata history is intact (98 versions, 471 runs before the check).
  - Compatibility with the old stand: on the first `up` compose re-created the `repro-net` network as `internal` (previously `internal=false`), while the PostgreSQL containers stayed attached without DNS aliases and the controller could not find `postgres-meta` (known limitation 3 of the update above). Fixed by re-creating only the two DB containers (`up -d --force-recreate --no-deps postgres-meta postgres-testapp`); the volumes were kept.
  - The seed hash `9298b7a3…` is the same in the repository file, in the controller container's file and in the startup log; `/healthz` 200.
- **FR02, `TestReset_ClearsPreviousRunState` alone — PASS (2 runs in a row on the final code; one more PASS before the diagnostics of foreign rows were added).** Observations of one run:
  - run 1: ORIGINAL_FAILURE, counts `1,2,1`;
  - after the tampering: `1,1,1,tampered`;
  - run 2 and run 3: PASS, `1,1,1`;
  - assertions `2,true`, `1,false`, `1,false`;
  - metadata: `147,656,630` → `147,659,633` (versions, runs, assertions);
  - after the test the test-app DB has only the rows of run 3 (`completed`, `succeeded`, `reserved`).
- **Mutation check of the live test.** A mutant controller binary (`go build -overlay`, `runner.go` unchanged) was copied into the container and restarted:

  | Mutant | Result |
  |---|---|
  | no `TRUNCATE` | FAIL: `orders` still had rows of another run |
  | `TRUNCATE` without `orders` | FAIL (`orders`) |
  | `TRUNCATE` without `payments` | FAIL (`payments`) |
  | `TRUNCATE` without `inventory_reservations` | FAIL (`inventory_reservations`) |
  | only `run-*` rows deleted | run 1 passes; after the tampering FAIL: a foreign `orders` row survived the reset |

  After this the controller container was re-created from the image with the same digests. The SHA-256 of `/app` matches the image, the image ID matches the pinned one.
- **Full set** `REPRO_CONTROLLER_URL=http://127.0.0.1:7100 go test -tags=integration -count=1 -v ./tests/integration/...`:
  - top level: 18 tests, of them **16 PASS, 1 FAIL, 1 SKIP**;
  - SKIP: `TestCLI_InfraErrorExitCode` (needs `REPRO_CLI_DISRUPTIVE=1`, stops a service; not run);
  - subtests: SKIP `TestCLI_FR14_ExitCodesAgainstStand/TIMEOUT_exits_12` (known limitation: a live TIMEOUT is unreachable without changing the SUT), the rest PASS;
  - FAIL: `TestReset_ClearsPreviousRunState` — a defect was found, see below.
- **FR07.** `TestEnvironment_PinsOnImportAndBlocksMismatch` PASS: a foreign `seed_hash` → 409 with both hashes, `?repin=true` → 200, the run is accepted. The new scenario version pins the seed hash, 7 image IDs (including the ID of the running controller) and `checkout_timeout_ms=15000`.
- **Harness.** `go run ./tests/experiment run -config tests/experiment/configs/debug-smoke.json -base-url http://127.0.0.1:7100 -dry-run` → exit 0: both scenarios `seed hash verified`, `stand OK … dirty=true … seed 9298b7a32810`, all 5 images "built from a dirty tree at this commit". Nothing was created (77 files in `tests/experiment/out` before and after), `tests/results.csv` — header only. No official campaigns were run.

### Defect found (a separate blocker): a write of a cancelled run lands in the next run

*Fixed in DEMO-74 (7 December 2026), see the DEMO-74 section below. The text below describes the state on 3 December.*

- **Observation.** In the full set `TestReset_ClearsPreviousRunState` runs right after `TestCancel_RunAndReduction`. Run 1 found in `inventory_reservations` a row `…-red-…-c1`, that is, a row of the reduction candidate cancelled in the cancel subtest. The row was created at 13:04:14.670, and the run it landed in was created at 13:04:14.592 and had already passed the reset. The sequence of the two tests reproduces this reliably; alone the test passes.
- **Cause.**
  - The `delay` action in the proxy (`src/proxy/main.go`, `time.Sleep`) ignores request cancellation and forwards the request to inventory after the pause anyway.
  - The Go server cancels `r.Context()` on a client disconnect only after the handler has read the request body, and the proxy sleeps without reading it.
  - This was confirmed by a separate experiment: without reading the body the context after the pause is `nil`, with reading it is `context canceled`.
  - So a request that orders has already given up (a cancel or the client's own 3 s timeout) writes a reservation into the next run's DB 2.5 s later.
- **Scope.**
  - The defect existed before DEMO-64. The previous version of the test did not notice it: run through `-overlay` after the cancel test it passes, because the row lands in run 1, which the old test did not check.
  - The row-count check in the runner catches writes only within the reset window, not after it.
  - Risk for the experiments: any delay that is longer than the orders client timeout, or is interrupted by a cancel or a budget deadline, can pollute the next candidate. The DEMO-50 debug scenarios use 20 ms delays, but tests/EVALUATION.md plans a "delay longer than the retry timeout" scenario.
  - The verdicts of the observed runs did not change: the oracle counts payments only by the `order_id` of its run, and the foreign row carries another run's `order_id`.
  - A related risk found by reading the code and not reproduced live: if a delayed request of the same run arrives after the oracle check (a payment delay longer than the orders client timeout of 3 s), the second payment is not counted and the run can get a false PASS.
- **Not fixed in DEMO-64; tracked as a separate task.** The fix touches the proxy, the controller and probably the test DB, as well as FR13 (Tamerlan), so it is outside DEMO-64. A narrow proxy fix is not enough:
  - orders writes to the DB directly, bypassing the proxy;
  - on context cancellation pgx does not cancel a query already sent to PostgreSQL, so the write can complete after the cancel.
- **Consequence for DEMO-64.** The extended FR02 test was not weakened. Until the defect is fixed, the full integration set does not pass.

### Limitations

1. The seed hash identifies the bytes of the file, not the DB state and not the schema. A change of `testapp_schema.sql` is noticed by FR07 only through the image IDs of the Go services, that is, when the stand is started with digests; no field compares the schema in the `postgres-testapp` volume.
2. The row-count check after the reset is not a check of the baseline contents.
3. The reset does not touch the test DB schema, the metadata DB or the containers.
4. The reset does not isolate from requests of the previous run that arrive after it (the defect above): FR02 holds at the moment of the reset but does not guarantee isolation from "late" writes. *Removed in DEMO-74.*
5. Restoring a *non-empty* seed with a test seed file was not checked: the controller reads the seed from the image, and the test-app DB is reachable only inside `repro-net`. Deferred as disproportionate.
6. `src/runner/runner.go` was not `gofmt`-formatted (struct field alignment) before this task; the file did not change.
7. Syncing docs/ReproService_Report_EN.docx/.pdf and the Russian report docs/ReproService_Report.docx/.pdf (the Russian report has no Markdown source) with the corrected description of the reset is waiting for DEMO-67; these files were not regenerated here. *(The Russian report was removed from the repository on 11 December 2026; it is kept under the `pre-defense-1` tag.)*

## Update: 3 December 2026 — DEMO-39 (FR13, TC-FR13: request order)

Before, only the `depends_on` DAG and the rejection of a cycle at import were checked. Now the proxy also enforces the order during a run.

How it works:
- A request that matches an intervention with `depends_on` is held by the proxy until all its predecessors have executed in the same run. A predecessor counts as executed when the proxy has finished handling its request (the delay has elapsed, the error has been returned or the response has been dropped).
- The wait is bounded by `DEPENDENCY_HOLD_MS` (default 2000 ms, less than the 15 s checkout timeout). If a predecessor has not executed within this time or is not active in the run at all, the request goes on **without** a fault. The journal gets an event with that intervention's `action_id` and `result: "held"`.
- `DELETE /admin/runs/{run_id}/activate` now also returns `blocked` (how many times the intervention was released without a fault). The controller gives such a run INAPPLICABLE with the reason "intervention X was not applied: its predecessor (depends_on) did not execute first". TIMEOUT still takes precedence.
- Finishing a run releases held requests at once. *Changed in DEMO-74: a held request gets 503 when the run ends and is not sent upstream (the old behaviour forwarded a request of an already finished run).*

Tests:
- `src/proxy/dag_test.go` (4): a request waits for its predecessor and goes after it with its own fault; the predecessor did not come → the request is released without a fault after the window, `blocked=1`, a `held` event; the predecessor is not active → no wait; finishing the run releases the request. Without the implementation all four fail (checked).
- `src/controller`: `TestClassify_BlockedByUnexecutedPredecessorIsInapplicable`, decoding of `blocked` in `TestProxyClient_Deactivate_MissingFiredIsError`.
- `go test ./...` — all green. The integration tests on the live stand pass, except the known `TestCLI_FR14_ExitCodesAgainstStand` on Windows (DEMO-65).

Live check (stand rebuilt with `scripts/stand-up.sh`):

| Scenario | Interventions | Outcome | Journal |
|---|---|---|---|
| fr13-in-order | `drop-charge` on payments, then `delay-reserve` on inventory with `depends_on: [drop-charge]` | ORIGINAL_FAILURE | `dropped` on payments, then `faulted` on inventory |
| fr13-wrong-order | `delay-charge` on payments with `depends_on: [delay-reserve]` (inventory is called later) | INAPPLICABLE, reason about the predecessor | `held` on payments after ~2 s, then `faulted` on inventory |

Limitations:
- The demo SUT calls the services one after another, so a wrong order ends in a wait and INAPPLICABLE, not in reordered requests. Reordering is possible only for parallel requests.
- The web UI does not know the `held` result yet: it is missing from `EventResult` in `src/web/src/types.ts` (Askhat's task, DEMO-69).

## Update: 7 December 2026 — DEMO-74 (FR02/FR09: isolation between runs and a safe end of a run)

Fixes the blocker from the DEMO-64 section: a request of a cancelled or finished run can no longer change the data of the next run, and no verdict is given while the run's side effects are not finished.

### Cause

- proxy: the `delay` action (`time.Sleep`) and the FR13 hold forwarded the request after the wait even if the run had already ended; the request context was not cancelled because the body had not been read.
- controller: the oracle and the proxy deactivation came right after checkout; the run's requests still in the proxy or in a service were neither waited for nor stopped.
- DB: the reset restored the baseline only at the moment of the reset; nothing stopped a write of the previous run from reaching the DB after it. orders writes to the DB directly, and pgx does not cancel a query already sent, so a proxy fix alone is not enough.

### Solution (three levels)

1. **A run fence in the test-app DB** (`src/runner/fence.go`): a `repro_fence` row and a trigger on the three tables; Reset opens the fence for the new run in the same transaction, Seal closes it. Writes with a foreign `order_id` or with a closed fence are rejected (SQLSTATE `RF001`). The migration is idempotent and is applied to an existing volume at controller start.
2. **Request lifecycle in the proxy**: run scope, `settle`, finishing without forwarding delayed and held requests, 503 for requests of a finished run, accounting of late and ambiguous requests, `abort-active` for recovery.
3. **End of a run in the controller**: settle (window = `checkout_timeout`) → deactivate → seal → oracle; unfinished → INFRA_ERROR; cancel and TIMEOUT end without settle; the stand is recovered before a run is admitted after a failure and after a restart; `MarkInterrupted` at start; events of a finished run → 409 `RUN_FINALIZED`.

Details: src/runner/README.md, src/proxy/README.md, src/controller/README.md, docs/07-architecture.md.

### Contract changes

- `TestProxy_FinishReleasesHeldRequest` expected a held request to go upstream (200) after the run ended. That is exactly forwarding a request of a finished run; the test now expects 503 and no upstream call.
- The live FR02 test (`TestReset_ClearsPreviousRunState`) first checks that ordinary INSERT and UPDATE of foreign rows are rejected by the fence, then does the old tampering around the fence (`session_replication_role = replica`). All previous checks are kept.
- FR04: a delayed request that the caller has given up on reaches upstream after the delay if the run is still going (src/proxy/README.md). The shipped and debug scenarios (20–50 ms delays) are not affected.
- New reduction state `INTERRUPTED`; new API answers: 409 `RUN_FINALIZED`, 400 on a `run_id` mismatch; proxy: 503 `RUN_ENDED` / `RUN_NOT_ADMITTING`.

### What was run offline (macOS, Go 1.25)

- `gofmt -l` on the changed and new files — empty; `git diff --check` — clean; `go build ./...`, `go vet ./...`, `go vet -tags=integration ./tests/...` — OK.
- `REPRO_TEST_PG_DSN=… go test -race -count=1 ./...` (a throwaway `postgres:16-alpine` in a separate container, not the stand) — all packages OK, including 10 fence tests and 2 store tests with a DB. Without `REPRO_TEST_PG_DSN` these 12 tests SKIP.
- Concurrent proxy tests (`ConcurrentArrivalsVersusFinish` and others) — 30 runs in a row with `-race`, no failures.
- `scripts/validate_package.py` in the working copy **fails**: `rglob('*.json')` meets 13 files `src/web/node_modules/*/tsconfig.json` with comments (all gitignored, unrelated to DEMO-74). On a copy of only the tracked and new non-ignored files — `OK: required files, 23 sources, 22 tasks, 3 diagram pairs and PPTX container`.

### Mutation check

Offline (each mutant is applied to the source, the package tests run, then the source is restored and its SHA-256 compared), 9/9 detected:

| Mutant | Failing tests |
|---|---|
| the fence lets everything through | 5 fence tests with a DB |
| delay is `time.Sleep` ignoring the end of the run | 4 proxy lifecycle tests |
| the FR13 hold releases the request on finish | `TestProxy_FinishReleasesHeldRequest` |
| finish does not wait for the handlers | 6 proxy tests |
| no settle | 8 controller tests |
| no stand recovery | 15 controller tests |
| cleanup in the run's cancelled context | `TestEnd_CancelAbortsAndSealsWithLiveContext` |
| recovery ignores requests in flight | `TestRecovery_PendingRequestsOrSealAllFailureBlockAdmission` |
| a failed Activate does not mark the stand | `TestRecovery_FailedActivateMarksStand` |

Live (images from the mutated code, then rebuilt from the real one):

| Mutant | Result |
|---|---|
| A: old delay/hold in the proxy | delay and FR13 lifecycle tests FAIL; Cancel→Reset 3/3 PASS — the DB fence keeps the isolation |
| B: old proxy, finish without waiting, fence off | the original defect reproduced 3/3 (`acceptance_test.go:341`, reservation row `…-c1`); the late-write test FAIL |
| C: like B, but with the fence on | Cancel→Reset 3/3 PASS; fence rejections 35→47 (6 deliberate writes of the test + 6 late ones) |
| D: no settle | `LongDelayWithRetry` and `SettlementTimeout` give a false PASS — the tests catch it |
| E: no recovery | the restart test FAIL (the next run INFRA_ERROR, stand busy) |

### Live check on the final build (7 December 2026)

- **Stand.** `docker compose -f deploy/docker-compose.yml -f deploy/compose.local-port.yml`, controller on 127.0.0.1:7100. The Go services were built from the working tree with `SOURCE_REVISION=06cdc6c954a6f73a528a0de2ddddbd77e3b2b32d-dirty` (no commit was made) and started with `STAND_IMAGE_DIGESTS`. Image IDs: controller `417cbf1c747c`, proxy `ac71d9b58c1a`, orders `d87813642e8e`, payments `4ae8e0206ca6`, inventory `293fcc1c167c` (orders, payments and inventory are byte-identical to the build before the final fixes: their code did not change), postgres `81e77a483348`.
- **Required regression** `TestCancel_RunAndReduction` → `TestReset_ClearsPreviousRunState`, 10 consecutive attempts without retries: **10/10 PASS**. In each attempt exactly 2 fence rejections (the deliberate writes of the FR02 test, counter 48→68) and 2 proxy lines "not forwarded" (the delayed requests of the cancelled run were not forwarded). The first series, on the build before the review fixes, was also 10/10.
- **New live tests** `tests/integration/lifecycle_test.go` (7), all PASS:
  - cancel during an injected delay and during an FR13 hold — the request is not forwarded, no rows of the run in the DB;
  - a 4500 ms delay with an orders retry — settle waits for the request, ORIGINAL_FAILURE with 2 payments (before — a false PASS);
  - a 25000 ms delay — INFRA_ERROR `settlement incomplete` after ~19 s, no verdict;
  - a late write and an event of a finished run — `RF001` and 409 `RUN_FINALIZED`;
  - a 5 s reduction budget exhausted in the middle of a candidate (candidate CANCELLED) — the next run is clean, the fence is closed;
  - a controller restart in the middle of a run (`REPRO_DISRUPTIVE=1`) — the interrupted run INFRA_ERROR, exactly 0 payments (the delayed payment was rejected by the fence), the next run recovers the stand and passes.
- **Full set** `REPRO_DISRUPTIVE=1 REPRO_CONTROLLER_URL=http://127.0.0.1:7100 go test -tags=integration -count=1 -v ./tests/integration/...`: top level **24 PASS, 0 FAIL, 1 SKIP**; subtests 23 PASS, 0 FAIL, 1 SKIP. SKIP: `TestCLI_InfraErrorExitCode` (needs `REPRO_CLI_DISRUPTIVE=1`; in a separate run — PASS, exit 20, INFRA_ERROR on the reset health check, inventory restored) and `TIMEOUT_exits_12` (a live TIMEOUT is unreachable, known limitation).
- **Harness** `go run ./tests/experiment run -config tests/experiment/configs/debug-smoke.json -base-url http://127.0.0.1:7100 -dry-run` → exit 0, `seed hash verified`, provenance "built from a dirty tree at this commit"; nothing created, `tests/results.csv` — header only. The DEMO-50 experiment was not run.
- **Preservation.** The seed hash `9298b7a3…6ac9` matches in the repository, in the controller container and in its log; `deploy/sql` did not change. The stand volumes are the same (created 2026-12-01), none was removed or re-created. The metadata only grew (versions, runs, events, assertions, reductions, candidates): 172/698/2488/660/75/417 before DEMO-74 → 405/1309/4516/1180/140/638 after.

### Cross-check

A read-only review of the backend and of the tests, done before the team review. Critical — 0. Fixed:

- **High (tests):** the restart test allowed 1 payment of the interrupted run — it now requires 0. The fence tests with a DB are skipped without a DSN — how to run them is documented above and in src/runner/README.md.
- **Medium:**
  - a failed or ambiguous `Activate` did not mark the stand for recovery (it could block the stand until a restart);
  - FR04 — the change of the delay semantics is documented;
  - untested paths are covered: cleanup with a live context, requests in flight and a SealAll error during recovery, moving a row into an admitted run, the timeout of an ordinary forward, the store (`InsertEvent`, `MarkInterrupted`);
  - flaky timings in the tests were replaced with signals.
- **Low:**
  - a repeated activation lost the accounting of requests in flight;
  - a request body without a server read timeout could hold the counter forever;
  - a request with an unreadable body counted as an applied intervention;
  - the fence migration had no `lock_timeout`;
  - an inaccurate comment about the lock order;
  - the admin settle did not stop waiting when the controller went away;
  - the admin API JSON contract had no test.

Also found with `-race` and fixed: an upstream call already started when the run ends is now completed (bounded by the upstream timeout) instead of being cut off in an unknown state.

### Limitations

1. All services and the controller use one superuser role of the test-app DB: the fence protects against late writes of our own services, not against a client that disables triggers.
2. The fence identifies an execution by `order_id`; a non-empty seed with rows shared between runs will need another binding.
3. Requests of a run that do not finish within the settle window (15 s) give INFRA_ERROR, not a verdict; the scenario import does not yet reject delays of about 15 s and more.
4. The FR04 change (a delayed request arrives after the caller has given up) — results of old scenario versions with a delay longer than the caller's timeout are not comparable with the new ones.
5. The `repro_fence_rejections` counter and `generation` are diagnostics; the controller makes no decisions on them.
6. A live TIMEOUT is still unreachable without changing the SUT. *Removed in DEMO-63 without changing the SUT: see the DEMO-63 section.*
7. docs/ReproService_Report*.docx/.pdf were not regenerated (DEMO-67).

## Update: 8 December 2026 — DEMO-63 (FR06: TIMEOUT live)

TIMEOUT was obtained for the first time on the live stand, on the ordinary demo SUT, without changing production code, the stand configuration or the scenario environment (FR07). Before this task the metadata DB had no run with the TIMEOUT outcome.

### The previous limitation and its cause

- Before, TIMEOUT was checked only by unit tests (`classify`, `executeOnce`, CLI process tests). The live subtest `TIMEOUT exits 12` was marked SKIP: "orders limits each payments call to 3 s and makes at most 2 attempts".
- The timeout hierarchy (checked in the code and live):

  | Level | Limit |
  |---|---|
  | controller → orders (`runCheckout`, directly, not through the proxy) | 15 s, context; `SUTClient` has no timeout of its own |
  | orders → payments / inventory (through the proxy) | 3 s client per call; payments at most 2 attempts, inventory 1 |
  | proxy: `delay` | waits for the timer or the end of the run; the caller gives up after 3 s |
  | proxy: FR13 hold | `DEPENDENCY_HOLD_MS` 2 s |
  | proxy → upstream | `UPSTREAM_TIMEOUT_MS` 10 s |
  | DEMO-74: settle after checkout | 15 s, then INFRA_ERROR |
  | DEMO-74: abort, seal, fence `lock_timeout` | 10 s per step; `lock_timeout` 5 s |
  | reduction budget | 600 s or 100 runs (BUDGET_EXHAUSTED, unrelated to TIMEOUT) |
  | CLI `-timeout` | 120 s by default (WAIT_TIMEOUT, code 22, not a run TIMEOUT) |

- So a proxy fault does not bring checkout to 15 s. orders gets a 502 after ~9 s at most, and the controller sees no timeout.
- Checked with a probe (not in the repository): an 8 s delay on both payments attempts. orders gave up after about 6 s (status `payment_failed`). The DEMO-74 settle waited for both delayed payments, and the result was ORIGINAL_FAILURE after ~11 s. A longer delay gives INFRA_ERROR "settlement incomplete" (`TestLifecycle_SettlementTimeout_IsInfraError`).

### How it is reproduced

- The only checkout step without its own limit is the orders write to the DB: it runs under the checkout request context.
- `tests/integration/timeout_test.go` (helper `armSlowCheckout`) holds a lock on the run's own order row. This is lock contention, a real cause of a hanging service.
- The helper is one `DO` block in a separate psql session (`application_name = demo63-order-row-lock`):
  1. waits until the DEMO-74 fence admits the next run (`generation` above the current one), that is, it starts after Reset and does not conflict with TRUNCATE;
  2. waits for the first orders write of this run and takes a `FOR UPDATE` row lock (1–6 ms after it appears). The 1.5 s payments delay, within the orders client timeout, only widens the window and does not affect the outcome;
  3. records from `pg_locks`/`pg_blocking_pids` when the final orders write `UPDATE orders SET status='completed'` started waiting and when it stopped without getting the lock;
  4. releases the lock when the fence is closed.
- The helper writes nothing.
- The helper's limits:
  - waiting for the run admission — at most 60 s;
  - if the run ended before the orders write, the helper exits holding nothing;
  - `statement_timeout` 120 s;
  - the test cleanup ends the helper session and checks that it is gone.
- The chain to TIMEOUT:
  - after 15 s the controller deadline fires and `SUTClient` aborts the request;
  - Go cancels the request context in orders, pgx sends PostgreSQL a cancel request, and the waiting write is cancelled ("canceling statement due to user request" in the PostgreSQL log);
  - the controller gets `context deadline exceeded`, `runCheckout` returns `timedOut`, `classify` gives TIMEOUT.
- The end of the run follows the DEMO-74 cancel path, without settle: the proxy ends the run scope, then the fence is sealed, then the oracle runs and the outcome is saved.
- The controller deadline and `checkout_timeout_ms` did not change: the test checks that the scenario version pinned 15000. The stand configuration did not change either.

### What the test checks

`TestFR06_LiveTimeout`:
- **Deadline.** The final orders write waited for the lock and was cancelled 14.5–16 s after the checkout start. The interval is measured with the host's monotonic clock at the arrival of the helper's notifications.
- **Outcome.**
  - API: `COMPLETED / TIMEOUT / "checkout did not complete within the timeout"`, not CANCELLED, OTHER_FAILURE, INFRA_ERROR or WAIT_TIMEOUT;
  - the same is written in `runs` of the metadata DB;
  - oracle assertion `payment_exactly_once|false` (one payment before the deadline);
  - outcome TIMEOUT, not OTHER_FAILURE for a broken checkout.
- **Cleanup.** Fence `sealed,<run>`. The order row stayed `pending`: the final write was not applied.
- **Nothing arrives later.**
  - After the end of the run the fence rejection counter does not change: the run's write does not even try to execute;
  - the number of events does not change; a late event gets 409 `RUN_FINALIZED`;
  - the run record (state, outcome, `updated_at`, assertion) does not change until the end of the test, including after the next run.
- **Next run.** An ordinary run passes (PASS); after its Reset only its own rows remain.

`TestCLI_FR14_ExitCodesAgainstStand/TIMEOUT exits 12`:
- the built `reprocli` with the same helper exits with code 12, `result TIMEOUT`, `deadline_exceeded=false`, without a cancel from the CLI;
- the order row stayed `pending`, the fence is closed;
- the next CLI run — PASS, only its rows remain.

### Results (stand on 127.0.0.1:7100, macOS ARM64, Docker Desktop)

**Stand and branch check.**
- Branch `task-demo-63` fast-forwarded to `main` `bdc6328`; DEMO-74 (`845834f`) is included.
- The Go services were rebuilt from a clean tree with `SOURCE_REVISION=bdc632894f7c875aed78efe4b302b263901e2385` and `STAND_IMAGE_DIGESTS`.
- Cancel → Reset before the changes: **3/3 PASS**.

**Three consecutive runs of the final test: 3/3 PASS**, each together with the CLI subtest (exit 12). No retries within the series. Time from the lock on the new order row, host monotonic clock:

| Run | orders write waits | Write cancelled (deadline) | Lock released | POST → terminal state |
|---|---|---|---|---|
| 1 | 1.515 s | 15.010 s | 15.021 s | 15.12 s |
| 2 | 1.526 s | 15.023 s | 15.034 s | 15.07 s |
| 3 | 1.510 s | 15.011 s | 15.023 s | 15.11 s |

By the DB clock from the checkout start: fence seal 15.004–15.022 s, outcome saved 15.013–15.029 s. So the cleanup after the deadline (proxy finish + seal + oracle + save) takes a few milliseconds.

**A measurement defect found.** In the first series on the final version of the test, attempt 1 failed and attempts 2 and 3 passed.
- The test then measured the deadline by the DB clock, and the Docker VM clock jumped forward by about 14 s during the run.
- Both DBs showed 29.04 s from run creation to the end, while the host monotonic clock showed 15.07 s, and the test duration (26 s) matched the passing runs.
- The controller deadline is a monotonic Go timer, so the run itself was correct.
- The test was fixed: intervals are measured with the host monotonic clock, the DB time is only logged. Then a new series of three runs was done (above).

**Mutations (live), all detected, the source restored with a SHA-256 check:**

| Mutant in `src/controller/orchestrator.go` | Result |
|---|---|
| TIMEOUT classified as OTHER_FAILURE | `TestFR06_LiveTimeout` FAIL (outcome OTHER_FAILURE); CLI subtest FAIL (exit 11 instead of 12) |
| deadline ×2 (30 s) | FAIL: the write was cancelled after 30.01 s. Repeated on the final test: INFRA_ERROR (see limitation 4) |
| deadline ÷2 (7.5 s) | FAIL: the write was cancelled after 7.50 s (also checked on the final test) |

There was no internet access during the work, so `docker build` could not check the base image. The mutant images were built like this: the controller binary was built on the host (`GOOS=linux GOARCH=arm64`) and laid over the local clean image with `docker commit`, labelled `…-dirty-mutant-*`. After the mutations the clean controller image (`9716545a20ea`, the official build of clean `bdc6328`) was put back and the mutant images were removed.

**Offline.**
- `go build ./...`, `go vet ./...`, `go vet -tags=integration ./tests/...` — OK; gofmt and `git diff --check` — clean.
- `go test ./...` and `go test -race ./...` — all packages OK.
- `REPRO_TEST_PG_DSN` on a separate throwaway PostgreSQL: 12 fence and store tests with a DB PASS. The DEMO-74 code did not change; the tests were run as a control.
- The TIMEOUT unit coverage is unchanged:
  - controller: `TestClassify_TimeoutNeverOriginalFailure_Exhaustive`, `TestExecuteOnce_CheckoutTimeouts_AreTimeoutNeverOriginalFailure`, `TestEnd_TimeoutAbortsWithoutSettleAndSeals`;
  - CLI: `exitcode_test`, `process_test`, `run_test`.

**Live sets on the final code.**
- DEMO-74 Cancel → Reset: **3/3 PASS**, 2 deliberate fence rejections in each attempt.
- Full set `REPRO_DISRUPTIVE=1 REPRO_CONTROLLER_URL=http://127.0.0.1:7100 go test -tags=integration -count=1 -v ./tests/integration/...`:
  - top level **25 PASS, 0 FAIL, 1 SKIP**: `TestCLI_InfraErrorExitCode` needs `REPRO_CLI_DISRUPTIVE=1`; in a separate run — PASS, exit 20;
  - subtests **24 PASS, 0 FAIL, 0 SKIP** — the `TIMEOUT_exits_12` SKIP is gone;
  - set duration 161 s, within the default `-timeout` of 10 min.
- Harness `-dry-run`: exit 0, `seed hash verified`, `image provenance: match`. `dirty=true` only because of uncommitted test files. Nothing created, `tests/results.csv` — header only. DEMO-50 was not run.
- `scripts/validate_package.py` in the working copy still fails on 13 gitignored `src/web/node_modules/*/tsconfig.json` with comments. On a copy of the tracked and new files — OK. The validator did not change.

**Preservation.**
- The stand volumes are the same (created 2026-12-01), the set of volumes did not change.
- The seed hash `9298b7a3…6ac9` matches in the repository, the container and the controller log.
- The metadata only grew: 405/1309/4516/1180/140/638 → 648/1706/5589/1520/163/748 (versions, runs, events, assertions, reductions, candidates).

### Cross-check

A read-only review of the backend and of the tests, done before the team review. Critical and High — 0. Fixed:
- **helper limits:**
  - waiting for the run admission — at most 60 s;
  - exit without a lock if the run ended before the orders write;
- **cleanup:** an error ending the helper session is reported, after which the test checks that the session is gone;
- **lower bound of the deadline window** 14.5 s instead of 14.9 s — robustness on a loaded VM;
- **assertions about late writes** were replaced with a check that the fence rejection counter does not change. In a passing run orders has already cancelled the write, so there is nothing for the fence to reject. The fence rejection is checked by the DEMO-74 test;
- **re-reading the run record** (together with `updated_at` and the assertion) at the end of the test;
- **response code** `RUN_FINALIZED` for a late event;
- **`pending` check** in the CLI subtest;
- **wording made precise:** live TIMEOUT is shown against OTHER_FAILURE, against ORIGINAL_FAILURE by unit tests; the pgx cancel mechanism is described in the test header.

### Limitations

1. The SUT delay is created from outside: the test holds a row lock in the test-app DB. This is not a proxy intervention. Through proxy faults TIMEOUT is still unreachable on the demo SUT (the 3-second orders client), and this is a property of the SUT, not of the controller.
2. At the moment of the deadline no proxied request of the run is in flight. The case "a delayed or held request after TIMEOUT" is covered by the DEMO-74 tests (`lifecycle_test.go`); here only the fact that the SUT's own write held across the deadline is not applied.
3. Cancelling the waiting orders write depends on the pgx driver sending a cancel request: a closed socket by itself does not interrupt a lock wait in PostgreSQL. If this changes, the test will fail rather than pass falsely.
4. Seen on the ×2 mutant, exists since DEMO-74, outside DEMO-63:
   - the proxy's HTTP server has a 30 s `ReadTimeout` without `IdleTimeout`, so an idle keep-alive connection is closed after 30 s;
   - when checkout lasted exactly 30 s, the controller reused the connection from `Activate` for `Deactivate` at the moment it was closed and got `connection reset by peer`; the run ended with INFRA_ERROR (safe, no verdict);
   - with the real 15 s deadline this coincidence does not happen on this path. A separate task is recommended: an explicit `IdleTimeout` on the proxy or an `IdleConnTimeout` below 30 s on the controller client.
5. docs/ReproService_Report*.docx/.pdf were not regenerated (DEMO-67).

## Update: 9 December 2026 — DEMO-43 (NFR03), replay-only harness mode

This is a check of the tool, **not** a reproducibility measurement: the official series of 30 replays was not run, the NFR03 status is not set, `tests/results.csv` contains only the header.

- **Implemented.** `replay.policy: original_set` in `tests/experiment`: the full set of interventions, no reduction; one record per replay; no replay is executed again; the `summary` command computes ORIGINAL_FAILURE / number planned and the 95% Wilson interval. The procedure is in `tests/experiment/README.md`.
- **Live smoke** (`configs/nfr03-smoke.json`, debug scenario `debug-drop-decoy`, 3 replays; not evaluation data): 3/3 ORIGINAL_FAILURE (`payment_exactly_once violated: expected 1, actual 2`), run IDs `run-1796760957793080422-4`, `run-1796760958216492589-7`, `run-1796760958659715798-10`; `verify` — integrity OK; the metadata DB has no reductions for these runs. A second start executed nothing (3 skipped), `-retry-infra` was rejected. Wilson 95% for 3/3: 0.439–1.
- **Image provenance.** The stand was not rebuilt: the images were built from `bdc6328`, HEAD is `e1009a8`, the tree has uncommitted changes. The harness recorded the mismatch; this is allowed only in debug.
- **Official config** `configs/nfr03-s1.json`: at the time of this smoke `-dry-run` exited with code 1 because the S1 scenario file did not exist yet.
- **Preservation.** The existing containers were only started and were stopped after the check; the list of Docker volumes did not change.
- **Next.** The team confirmed that S1 is enough for DEMO-43; `scenarios/s1-lost-payment-response.json` was added (its origin is in `tests/experiment/README.md`). Fixed after the review: `409 ENVIRONMENT_MISMATCH` is no longer retried as "stand busy"; an official replay requires `STAND_IMAGE_DIGESTS` matching the images; a final environment check and a repeated run ID check were added.

## Update: 9 December 2026 — DEMO-43 (NFR03), official series of 30 replays

Three different things, do not mix them:

1. **Debug smoke (the entry above):** 3/3 on `debug-drop-decoy` — a check of the tool, not evaluation data.
2. **Official NFR03 series (this entry):** 30 replays of S1.
3. **DEMO-50 comparison experiment:** not run, outside this task; `tests/results.csv` did not change (header only). *At the time of this entry. Later the same day DEMO-50 was run, see the DEMO-50 section below.*

**Result.** Planned 30, finished 30. ORIGINAL_FAILURE 30; PASS, OTHER_FAILURE, TIMEOUT, INAPPLICABLE, INFRA_ERROR, CANCELLED, INTERRUPTED — 0 each. Rate 100%, Wilson 95% **0.886–1.000**. `verify` — integrity OK. **NFR03 (≥27 of 30): met** for S1 on this stand. That S1 alone is sufficient was confirmed by the team.

**Limit of the conclusion.** The threshold refers to the observed count (≥27 of 30). It is not a proof that the reproduction probability is at least 90% with 95% confidence: even at 30/30 the lower Wilson bound is 0.886. All replays ran back to back, on one machine, within 13.3 s.

**Durations.** Run: median 17 ms, range 15–41 ms. Harness attempt: median 218.5 ms, 210–279 ms. Series from the first to the last replay: 13.3 s.

**Provenance.** Commit `1ba464b11ed000364fba89b58d47906aa29d9da9`, clean tree, `image provenance: match`; seed `9298b7a32810489c93eacc86a2d57edfd7893d529cd6b115f579e0df88756ac9`; `STAND_IMAGE_DIGESTS` matches the images of all 7 services. The stand was started with the steps of `scripts/stand-up.sh` with `deploy/compose.local-port.yml` (port 7100), without `web`. The list of Docker volumes and the volumes of both DBs did not change.

**Checks before the series.**
- `go test -race ./tests/experiment`, `go test ./...`, `go vet ./...`, `scripts/validate_package.py`, `git diff --check` — no errors.
- Integration tests on the rebuilt stand: 24 PASS, 0 FAIL, 2 SKIP (the disruptive `TestCLI_InfraErrorExitCode` and `TestLifecycle_ControllerRestartMidRun_RecoversSafely` were not enabled).
- FR07: the S1 import pinned 7 digests; a version with a foreign digest got 409 `ENVIRONMENT_MISMATCH`.
- `-dry-run` of the official config — exit 0.

**Evidence:** `tests/experiment/evidence/nfr03-s1/` (30 records, logs, manifest, summary, verify).

## Update: 9 December 2026 -- operator invariant catalog for the oracle (FR06, ADR-004)

Product track, task 1: the oracle no longer hardcodes its only invariant. Branch `product-configurable-oracle`, based on `main` at `7340057`; the stand was rebuilt from the branch head `5a0e876` plus the documentation changes of this entry (no Go changes after the rebuild).

**What changed.** Invariants come from a catalog file the stand operator owns (`ORACLE_CATALOG`), read once at controller start; unset means the shipped default with `payment_exactly_once` only. Scenarios and the API still name only an invariant ID (ADR-004). Each check runs in a `READ ONLY` transaction under a timeout (default 5 s). Scenario import refuses an unregistered invariant with `422 UNKNOWN_INVARIANT`. The internal violation kinds `duplicate`/`missing` became `original`/`other`, set by the catalog entry's `original_failure` direction; the run detail now says `below expected` / `above expected` instead of naming the kind. Details: `src/oracle/README.md`.

**Offline (Go 1.25 in Docker, Windows host).**
- `go vet ./...`, `go vet -tags=integration ./tests/integration/`, gofmt (CR-stripped) -- clean.
- `go test ./...` -- all packages PASS except `tests/experiment` `TestOfficialS1Scenario`, which fails identically on clean `main` (`7340057`): on a Windows checkout `deploy/sql/seed.sql` has CRLF endings, so its hash differs from the pinned LF hash. Not caused by this change; recorded as a separate defect below.
- New tests: `src/oracle/catalog_test.go` (validation, default/file loading, direction, query path with an operator catalog, shipped example), `src/controller/invariant_import_test.go`.
- `src/oracle/readonly_db_test.go` and the runner fence DB tests ran against a disposable `postgres:16-alpine` (`REPRO_TEST_PG_DSN` set) -- PASS, not skipped: a data-modifying CTE in a catalog query fails and the row survives.

**Live, Docker Compose stand, 9 December 2026.**
- Integration: `TestOracle_ClassifiesOutcomes` (4 subtests), `TestReduction_AllAlgorithms_ConfirmedBudgetedRepeatable` (2 scenarios x 3 algorithms), `TestZeroActiveInterventions_RunsCleanBaseline` -- PASS. The rest of the integration suite was not run for this change.
- `POST /api/scenarios` with `invariant_id: stock_not_negative` on the default catalog -> `422 UNKNOWN_INVARIANT`.
- Controller restarted with a compose override mounting an operator catalog (not committed; same entries as `config/oracle-catalog.example.json` plus a writing check): `payment_exactly_once` with the fault -> `COMPLETED ORIGINAL_FAILURE`; `reservation_once` with and without the fault -> `PASS` (the lost payment response does not duplicate the reservation); `sneaky_delete` (a `DELETE ... RETURNING` CTE) -> `INFRA_ERROR`, controller log `cannot execute SELECT in a read-only transaction (SQLSTATE 25006)`, both payment rows of that run still present. The stand was then restarted with the default configuration.

**Limits.**
1. The correlation key passed as `$1` is still the order ID of the hardcoded demo workload; workload, reset tables and proxy routes are not configurable yet (product tasks 2-4).
2. Only integer counts are compared; HTTP API checks are not supported.
3. The catalog file is trusted operator configuration; `READ ONLY` prevents writes but not an expensive query, which is bounded only by the timeout.

**Separate defect found.** `.gitattributes` has no `eol=lf` rule for `*.sql`, so on Windows `seed.sql` is checked out with CRLF and its hash does not match scenarios pinned on macOS/Linux (`TestOfficialS1Scenario`; FR07 would also refuse those scenarios on a Windows-built stand). Not fixed here.

## Update: 9 December 2026 -- DEMO-50, official comparison campaign (S1-S6, 3 algorithms x 10 trials)

Branch `demo-50-scenarios`, based on `main` at `162776f`. This is the first run of the comparison experiment of `tests/EVALUATION.md`; the harness is Aldiyar's (PR #9). Evidence: `tests/experiment/evidence/compare-s1-s6/` (README, `trials.jsonl`, `trials.csv`, raw files, `verify.txt`, `console.txt`).

**What was added.**
- `orders` retries a reservation once on a transport failure or a 5xx answer, like the charge call; scenarios S2, S3 and S5 need it. `inventory` is unchanged and not idempotent.
- Three demo invariants in the default oracle catalog (`reservation_exactly_once`, `paid_order_is_reserved`, `order_effects_exactly_once`); no oracle code changed.
- Scenarios S2-S6 in `tests/experiment/scenarios/` (S1 is the NFR03 scenario, unchanged), `scenarios_eval_test.go` pins their shape.
- `.gitattributes`: `*.sql text eol=lf`. On a Windows checkout `seed.sql` had CRLF, so its hash did not match the pinned one (`TestOfficialS1Scenario` failed on clean `main`, and official campaigns were refused). Fixed; the seed hash is now `9298b7a3...` on this host.
- `scripts/results_from_campaign.py` writes `tests/results.csv` as a projection of the evidence; `scripts/validate_package.py` now accepts a non-empty `results.csv` only if it equals that projection (checked: a file with one row removed is rejected).

**Offline.** `go vet`, gofmt (CR-stripped) and `go test ./...` -- clean (Go 1.25 in Docker). The tests that need `REPRO_TEST_PG_DSN` were not run in this step.

**Live, before the campaign.** Each of S1-S6 on the stand: full set -> ORIGINAL_FAILURE; ddmin and dependency_aware reduce to the designed sets (S2 -> 1, S3 -> 2, S5 -> 1 of two, S6 -> 3), confirmed. Pilot `pilot-s1-s6` (18 trials, 1 per scenario and algorithm): 18/18 completed, integrity OK.

**Campaign `compare-s1-s6` (official mode, commit `1284efd`, clean tree, image provenance match).** 180 planned, 180 completed, 0 INFRA_ERROR, 0 INTERRUPTED; every trial `stop_reason = minimal`, confirmed; every accepted set 10/10 replays ORIGINAL_FAILURE. `verify`: integrity OK. The session was interrupted once after trial 19 by an untracked file in the repository root that the team did not create (a local archive); no trial was repeated, the file was excluded locally and the same config was resumed.

**Findings (preliminary: six scenarios, at most four interventions each).**
- All 10 trials of a (scenario, algorithm) cell are identical: the stand is deterministic, so there is no run-to-run variability to summarise.
- ddmin and dependency_aware used the same number of runs and reached the same sets on all six scenarios: no effect of the implemented ordering.
- sequential used more runs than ddmin on S2, S3, S4, S5 (14/12/14/19 vs 13/10/13/13), the same on S1, and fewer on S6 (5 vs 6). The minimum is not unique: on S5 sequential ended on the other of the two independent failures.

**Not verified / limits.**
1. The ADR-005 observed-link ordering is not implemented: `dependency_aware` orders by the explicit `depends_on` only (`src/reducer/order.go`). This campaign therefore does not test the ADR-005 hypothesis; H1 was not reformulated.
2. No fixed ("corrected") version per scenario was prepared, so no BUG/FIX comparison on S2-S6.
3. One host (Windows 11, Docker Desktop), one campaign. The harness captures no host snapshot on Windows, so background processes were not recorded.
4. The open protocol choices were fixed for this campaign without team review: three algorithms (180 trials), `per_accepted_set` replay with 10 replays, `parent_not_reproduced: record_only`, and the `results.csv` column mapping (all listed in the evidence README).
5. S2 and S4 reductions take about 43 s each because of the injected 3.5 s delay; these times are not a performance benchmark.

## Update: 9 December 2026 — DEMO-76 (runner: FR02, FR09)

Product track, task 2: the stand reset and the run fence no longer hardcode the demo tables. Branch `product-configurable-reset`, first based on `main` at `162776f` (checks below ran on that tree, `162776f-dirty`), then rebased onto `main` at `6390c85` (DEMO-50 merged); the re-run after the rebase is listed at the end of this entry. Not reviewed by the team yet.

**What changed.** A reset profile (`RESET_PROFILE`, JSON; unset = the embedded demo profile with `orders`, `payments`, `inventory_reservations` keyed by `order_id`) lists the owned tables and each table's run column. `Reset` truncates, re-seeds and counts exactly these tables; the fence triggers are generated from the same list, with the run column as a trigger argument of one generic function. The migration replaces earlier fence triggers, including the pre-profile names. The fence rejection message says "run key" instead of "order". Schemas, seed (`9298b7a3...`), scenarios, oracle, proxy and the workload did not change. Details: `src/runner/README.md`.

### Environment
Windows 11 Pro, Docker 29.9.3, Go 1.25 in the `golang:1.25` container, disposable `postgres:16-alpine` for DB tests, Compose stand on `127.0.0.1:7000`.

### What was run
- gofmt (CR-stripped) on `src/runner/*.go`, `src/controller/main.go` → clean; `go vet ./...` → clean.
- `go test -count=1 ./...` with `REPRO_TEST_PG_DSN` set → all 10 packages ok.
- `go test -race ./src/runner/` → ok; `go test -v ./src/runner/` → 0 SKIP (all fence and profile DB tests ran).
- `docker compose -f deploy/docker-compose.yml up -d --build controller` on the existing volume → controller healthy; `pg_trigger` on the test-app DB shows exactly `orders`, `payments`, `inventory_reservations` with trigger `repro_fence` and argument `order_id` (the old `repro_fence_<table>` triggers were replaced).
- Integration suite in the Go container (`--network reproservice_repro-edge`) → 14 PASS, 0 FAIL, 12 SKIP (those need the Docker CLI, POSIX, or are disruptive).
- The skipped FR02/FR09 tests, as a Windows test binary from `tests/integration` with `REPRO_DISRUPTIVE=1`: `TestReset_ClearsPreviousRunState`, `TestReduction_PersistsCandidateAcceptanceInPostgres` and all 7 `TestLifecycle_*` (including the controller restart mid-run) → 9 PASS, 0 FAIL.

### Second profile (TC-FR02, runner level)
| Case | Expected | Observed |
|---|---|---|
| Reset under the `tickets`/`comments` profile (run column `run_ref`) with a one-row seed | tables truncated, seed row restored, run admitted | PASS |
| Write of the admitted run / of another run | accepted / `RF001` naming the table | PASS |
| Write to the unowned `audit` table | accepted, survives the next reset | PASS |
| Write of the run after `Seal` | `RF001` | PASS |
| Migration from the demo profile with old trigger names | only `comments`, `tickets` fenced; `orders` writable | PASS |
| Profile naming a missing table | migration fails, error names the table | PASS |

### Limitations
1. The second profile was verified against PostgreSQL through the runner API only, not end to end on the stand: the workload and the proxy routes are still the demo ones (DEMO-77, DEMO-78).
2. The fence still identifies a run by one text-compatible column equal to the run id; a seed with rows that runs modify would need another binding (unchanged from DEMO-74).
3. The profile is not part of the pinned environment (FR07).
4. `TestCLI_InfraErrorExitCode`, `TestIsolation_TestNetworkHasNoExternalRoute` and `TestFR06_LiveTimeout` were not run for this change.

**Re-run after the rebase onto `6390c85` (same day).**
- `go vet ./...`, `go test -count=1 ./...` with `REPRO_TEST_PG_DSN` → all packages ok; `src/runner` 0 SKIP.
- Whole stand rebuilt (`up -d --build`, DEMO-50's `orders` retry included) → healthy.
- Full integration suite as a Windows test binary from `tests/integration` with `REPRO_DISRUPTIVE=1` → 23 PASS, 2 FAIL, 1 SKIP. The two failures, `TestCLI_BuildProducesRunnableBinary` and `TestCLI_FR14_ExitCodesAgainstStand`, are `exec: "go": executable file not found` (the host has no Go); both PASS in the Go container on `reproservice_repro-edge`. `TestCLI_InfraErrorExitCode` was not enabled. `TestIsolation_TestNetworkHasNoExternalRoute` and `TestFR06_LiveTimeout` ran and PASS, so limitation 4 above applies to `TestCLI_InfraErrorExitCode` only.

## Update: 9 December 2026 — DEMO-77 (controller: FR03, FR06)

Product track, task 3: the run's business operation is no longer the hardcoded demo checkout. Branch `product-configurable-workload`, based on `main` at `1ec84c4`; all checks ran on the uncommitted working tree of that branch (`1ec84c4-dirty`). Not reviewed by the team yet.

**What changed.** `src/controller/sutclient.go` is replaced by `workload.go`: a workload profile (`WORKLOAD_PROFILE`, JSON; unset = the demo checkout on `ORDERS_URL`) describes the one HTTP request a run sends, with `{{run_id}}` and `{{logical_operation}}` placeholders. The orchestrator passes the run id as the correlation key (it already used the run id as the order id). The demo request, the services, schemas, seed, scenarios, oracle, proxy and runner did not change. Details: `src/controller/README.md`.

### Environment
Windows 11 Pro, Docker 29.9.3, Go 1.25 in the `golang:1.25` container, Compose stand on `127.0.0.1:7000`.

### What was run
- gofmt (CR-stripped) on `src/controller/*.go`, `go vet ./...` → clean.
- `go test -count=1 ./src/controller/... ./internal/...` → ok (new `workload_test.go`: 6 tests, 10 rejection subtests).
- Whole stand rebuilt (`up -d --build`) → healthy.
- Integration suite as a Windows test binary from `tests/integration` with `REPRO_DISRUPTIVE=1`, `TestCLI_*` excluded → 23 PASS, 0 FAIL; `TestCLI_*` in the Go container on `reproservice_repro-edge` → 2 PASS, 1 SKIP (`TestCLI_InfraErrorExitCode`, disruptive, not enabled).

### Live check: a second workload profile
Controller restarted with a compose override (not committed) mounting a profile that differs from the demo one: header `X-Workload: live-b-{{run_id}}`, `amount_cents` 500, `sku` `sku-live-2`. Scenario `config/scenario.example.json` imported as `workload-b-live`.

| Case | Expected | Observed |
|---|---|---|
| Controller reads `WORKLOAD_PROFILE` | starts healthy with the file | healthy; `WORKLOAD_PROFILE=/workload/workload-b.json` |
| Run with the lost payment response | `COMPLETED ORIGINAL_FAILURE` | `COMPLETED ORIGINAL_FAILURE` (run `run-1796818274279747992-1`) |
| Rows written by the run | values from the profile, not the demo | 2 payments `amount_cents` 500, `succeeded`; 1 reservation `sku-live-2` |

The controller was then restarted with the default configuration (`WORKLOAD_PROFILE` empty).

### Limitations
1. The second profile still drives the demo `orders` service; a different system under test needs DEMO-78 (proxy routes) and DEMO-79 (second demo SUT).
2. One request per run, judged only by its status; no multi-step workloads.
3. The profile is not part of the pinned FR07 environment.
4. The `X-Workload` header was sent but not observed on the server side in the live check; header templating is covered by `TestWorkload_SecondProfile`.
5. `python scripts/validate_package.py` fails with `Invalid YAML deploy/compose.local-port.yml: could not determine a constructor for the tag '!override'`, identically on clean `main` (`1ec84c4`); `deploy/` is not changed here. Pre-existing, not fixed in this task.

## Update: 9 December 2026 — DEMO-78 (proxy: FR04, FR05)

Product track, task 4: the proxy no longer falls back to the demo services. Branch `product-configurable-routes`, based on `main` at `41e2d3f`; all checks ran on the uncommitted working tree of that branch (`41e2d3f-dirty`). Not reviewed by the team yet.

**What changed.** Routes come from `ROUTES_FILE` (JSON route profile, new) or `ROUTES` (the existing compact form); exactly one must be set, and the built-in `payments`/`inventory` default is removed. Both forms are validated strictly. A pre-existing defect was found and fixed: an upstream base path was doubled on the plain forwarding path. `deploy/docker-compose.yml`, the services, controller, runner, oracle and scenarios did not change. Details: `src/proxy/README.md`.

### Environment
Windows 11 Pro, Docker 29.9.3, Go 1.25 in the `golang:1.25` container, Compose stand on `127.0.0.1:7000`.

### What was run
- gofmt (CR-stripped) on `src/proxy/*.go`, `go vet ./...` → clean; `go test -count=1 ./...` → all packages ok; `go test -race ./src/proxy/` → ok.
- `TestProxy_SecondRouteProfile` failed before the forwarding fix (`upstream saw /api/v2/api/v2/comment,/api/v2/open`) and passes after it.
- Whole stand rebuilt with the unchanged compose file → proxy log `routes=[inventory payments]`; integration suite from the host with `REPRO_DISRUPTIVE=1`, `TestCLI_*` excluded → 23 PASS, 0 FAIL; `TestCLI_*` in the Go container → 2 PASS, 1 SKIP (`TestCLI_InfraErrorExitCode`, disruptive, not enabled).

### Live check: route profile file
| Case | Expected | Observed |
|---|---|---|
| Proxy with `ROUTES` empty and `ROUTES_FILE` = `config/routes.example.json` (compose override, not committed) | starts with the file's routes | `routes=[inventory payments]` |
| `TestOracle_ClassifiesOutcomes`, `TestReduction_AllAlgorithms_ConfirmedBudgetedRepeatable`, `TestDoublePaymentScenario_ReproducesAndReduces`, `TestMultiFaultScenario_ReducerDropsDecoy` on that proxy | PASS | 4 PASS |
| Proxy with neither `ROUTES` nor `ROUTES_FILE` | exits, names the missing configuration | `Exited (1)`, log `no routes configured: set ROUTES_FILE (JSON route profile) or ROUTES (target=url,...)` |

The proxy was then restarted with the default compose configuration and the controller restarted; the stand is healthy.

### Limitations
1. The live check used the demo routes from a file; a different system under test behind the proxy is DEMO-79.
2. Routes are not part of the pinned FR07 environment.
3. The controller's `HEALTH_URLS` default still lists the demo services when the variable is unset (the compose file sets it); not changed here.

## Update: 9 December 2026 — DEMO-79 (second demo system under test)

Product track, task 5: a second, small system under test in the booking domain runs on the same core, configured only through its stand profile. Branch `product-second-sut`, first based on `main` at `41e2d3f` (checks below ran on that tree, `41e2d3f-dirty`), then rebased onto `main` at `49694f7` (DEMO-78 merged); the re-run after the rebase is at the end of this entry. Not reviewed by the team yet.

**What was added.** Services `src/services/booking` (entry, retries a call once) and `src/services/hotel` (holds are not deduplicated); `deploy/booking/` (schema, empty seed, reset profile, workload, invariant catalog, README); `deploy/docker-compose.booking.yml` (separate project `reproservice-booking`, internal network, controller on `127.0.0.1:7200`); scenario `config/booking/double-hold.json`; `tests/integration/booking_test.go` (runs only with `REPRO_BOOKING_CONTROLLER_URL`). No Go code of the core (controller, proxy, runner, oracle, reducer) and nothing of the first stand changed.

### Environment
Windows 11 Pro, Docker 29.9.3, Go 1.25 in the `golang:1.25` container; first stand on `127.0.0.1:7000`, booking stand on `127.0.0.1:7200`, both running at the same time.

### What was run
- gofmt (CR-stripped) on the new Go files, `go vet ./...`, `go vet -tags=integration ./tests/integration/` → clean; `go test -count=1 ./...` → all packages ok.
- `docker compose -f deploy/docker-compose.booking.yml config -q` → valid; `up -d --build` → all 6 services running, controller healthy; proxy log `routes=[hotel]`; controller started with the booking seed hash `d5182eac...`.
- Booking stand: `pg_trigger` shows the run fence on `bookings` and `room_holds` with argument `booking_id`; network `reproservice-booking_booking-net` has `internal=true`; the only published port is `127.0.0.1:7200`.
- Integration suite from the host with `REPRO_DISRUPTIVE=1` and `REPRO_BOOKING_CONTROLLER_URL=http://127.0.0.1:7200`, `TestCLI_*` excluded → 25 PASS, 0 FAIL (23 on the rebuilt first stand, 2 booking tests); `TestCLI_*` in the Go container → 2 PASS, 1 SKIP (`TestCLI_InfraErrorExitCode`, disruptive, not enabled).

### Live check (booking stand)
| Case | Expected | Observed |
|---|---|---|
| Import `config/booking/double-hold.json` | environment pinned to `booking-demo` and the booking seed hash | PASS (`TestBooking_StandProfileIsPinned`) |
| Scenario naming `payment_exactly_once` | `422`, not registered on this stand | 422 |
| Run with no interventions | PASS | PASS |
| Run with the quote delay only | PASS | PASS |
| Run with both interventions | `COMPLETED ORIGINAL_FAILURE` | `COMPLETED ORIGINAL_FAILURE` |
| Reduction with `ddmin`, `dependency_aware`, `sequential` | `[drop-hold]`, `minimal` | `[drop-hold]`, `minimal` for all three |
| Separate run with `drop-hold` only, rows of that run | 1 booking, 2 holds | booking `confirmed`, 2 holds on room `101` `held` |

### Limitations
1. Each check ran once; this is a functional check, not an experiment. The DEMO-50 harness does not target the booking stand yet.
2. No web UI on the booking stand.
3. `scripts/stand-up.sh` (FR07 image digests) covers only the first stand; the booking stand was started with a plain `up`, so digests were not compared.

**Re-run after the rebase onto `49694f7` (same day).** DEMO-78 removed the proxy's demo default; the booking stand sets `ROUTES` itself.
- `go vet ./...`, `go test -count=1 ./...` → all packages ok.
- Both stands rebuilt from the rebased branch; booking proxy log `routes=[hotel]`; both controllers healthy.
- Integration suite from the host with `REPRO_DISRUPTIVE=1` and `REPRO_BOOKING_CONTROLLER_URL`, `TestCLI_*` excluded → 25 PASS, 0 FAIL (2 of them booking); `TestCLI_*` in the Go container → 2 PASS, 1 SKIP (`TestCLI_InfraErrorExitCode`, not enabled).

## Update: 9 December 2026 — DEMO-80 (quickstart, partial)

Product track, task 6, the parts that need no team decision: a one-command start, a 15-minute guide, a template for connecting another Compose system, and a workflow that builds the core images on a version tag. Branch `product-quickstart`, based on `main` at `fb6a250`. Not reviewed by the team yet. **Not done:** the licence is not chosen, no image has been published (the workflow runs only on a `v*` tag or by hand), and no person outside the team has followed the guide, which is the task's acceptance criterion.

**What was added.** `scripts/quickstart.sh` (checks Docker, Compose, curl; builds and starts the demo stand; runs the double-charge scenario and a ddmin reduction; prints the result, UI and stop command; `REPRO_CONTROLLER_PORT` for another port); `docs/QUICKSTART.md`; `deploy/templates/own-system/` (compose file with the core configured by `stand/*` files and TODO placeholders for the user's services; core images named `${REPRO_IMAGE_PREFIX}-controller|proxy:${REPRO_TAG}` so published images can replace the build); `.github/workflows/images.yml` (controller, proxy, web to `ghcr.io/<owner>/reproservice-*`). No Go code changed.

### What was run
- `docker compose -f deploy/templates/own-system/docker-compose.yml config -q` → valid.
- `scripts/quickstart.sh` on the running stand → exit 0, `COMPLETED ORIGINAL_FAILURE`, minimal set `["fault-1"]`, `minimal`.
- Fresh `git clone` of the branch into a scratch directory; `scripts/quickstart.sh` checked out with LF; run with `COMPOSE_PROJECT_NAME=repro-fresh REPRO_CONTROLLER_PORT=7100 REPRO_WEB_PORT=8180` next to the existing stands → exit 0 in 87 s (Docker layer cache warm, so a first install on a clean machine takes longer), `COMPLETED ORIGINAL_FAILURE`, minimal set `["fault-1"]`; UI on 8180 answered 200 and its bundle points at `http://127.0.0.1:7100`. That stand was removed with `down -v`.
- Template followed as a user would: copied to a scratch directory, the example services replaced by the booking images (`reproservice-booking-booking`, `reproservice-booking-hotel`) with their environment, `stand/*` filled from `deploy/booking/`, route `hotel` → `http://dependency:8080`; `up -d --build` → healthy on `127.0.0.1:7300`, proxy `routes=[hotel]`; scenario imported with `compose_profile` `own-system`; run → `COMPLETED ORIGINAL_FAILURE`; ddmin → `["drop-hold"]`, `minimal`. That stand was removed with `down -v`.
- `.github/workflows/images.yml` was not run (it would publish images).

### Limitations
1. The guide was followed by its author, not by an outside user; time to complete for a newcomer is unmeasured.
2. The release workflow is untested until the first tag; the template's pull path (`--no-build` with published images) is therefore unverified.
3. `scripts/quickstart.sh` was run on Windows (Git Bash) only.
4. Licence not chosen; `docs/QUICKSTART.md` says so.

## Update: 9 December 2026 — DEMO-80 (licence and first image release)

Follow-up to the DEMO-80 entry above, at the user's request to decide the remaining items. Licence: MIT (`LICENSE`, PR #38; chosen without a team discussion). First release: tag `v0.1.0` on `e041f7b`.

### What was run
- Pushing tag `v0.1.0` started workflow `images` run #1 (https://github.com/nalrematvonessahk/reproservice/actions/runs/48312915645) → completed successfully.
- `docker pull` of `ghcr.io/nalrematvonessahk/reproservice-{controller,proxy,web}:v0.1.0` on this machine with no ghcr.io credentials in the Docker config → all three pulled; the anonymous token endpoint answered 200, so the packages are public.
- Template path with published images: the booking-filled template from the DEMO-80 entry, `REPRO_IMAGE_PREFIX=ghcr.io/nalrematvonessahk/reproservice REPRO_TAG=v0.1.0`, `docker compose pull controller proxy`, `up -d --no-build` → controller and proxy ran the published images; healthy on 7300; run → `COMPLETED ORIGINAL_FAILURE`; ddmin → `["drop-hold"]`, `minimal`. Removed with `down -v`.

### Limitations
1. Still open: a person outside the team following `docs/QUICKSTART.md` (the task's acceptance criterion).
2. The published web image has the API address `http://127.0.0.1:7000` built in; another controller port needs a local build of the UI.
3. The demo services (orders, payments, inventory, booking, hotel) are not published; `scripts/quickstart.sh` builds them.

## Update: 10 December 2026 — architecture v2 (control plane over gRPC, contracts, layout; NFR01, FR06, FR09, FR13, FR14)

Branch `arch-contracts`, based on `main` at `84e7228`. The Go code moved to the `cmd/` + `internal/` layout. The controller↔proxy control plane (activate, settle, finish, abort, event ingest) now runs over gRPC with protobuf contracts in `proto/`. The REST API is described in `api/openapi/controller.v1.yaml`, and a test checks it against the route table. Design and decisions: `docs/17-architecture-v2.md` (ADR-006, ADR-007). The REST API, scenario format, data plane, oracle, reducer and SQL schemas/seed did not change. The seed hash is unchanged. Not reviewed by the team yet.

### Environment
Windows 11 Pro, Docker 29.9.3, Go 1.25 in the `golang:1.25` container, Node 22.22.0, buf 1.76.0, Redocly CLI 2. The stands were built from the branch working tree just before it was committed (edits after the build were limited to tests and docs). Main stand on `127.0.0.1:7000`, booking stand on `127.0.0.1:7200`. Commit `2417bfe`.

### What was run
- gofmt (CR-stripped) over all `.go` files → clean. `go vet ./...` and `go vet -tags=integration ./tests/...` → clean. `go test -count=1 ./...` → all packages ok.
- `go test -race` on `internal/proxy` and `internal/controller/...` → ok.
- DB tests with `REPRO_TEST_PG_DSN` against a disposable `postgres:16-alpine` (`internal/controller/store`, `internal/runner`, `internal/oracle`) → 38 PASS, 0 FAIL, 0 SKIP.
- `buf lint` → clean. `buf generate` → no diff against the committed `internal/gen`. `redocly lint api/openapi/controller.v1.yaml` → valid.
- `web`: `npm run typecheck` → ok (including the compile-time checks of the hand-written types against the generated OpenAPI types). `npm test` → 203 passed, 4 skipped. `npm run build` → ok. `npm run gen:api` → no diff.
- `python scripts/validate_package.py` (in `python:3.12-alpine`) → OK.
- Fresh `docker compose -f deploy/docker-compose.yml up -d --build` and the same for `deploy/docker-compose.booking.yml` → all services healthy. Logs are JSON. Seed hash `9298b7a3…` is unchanged.
- `config/scenario.example.json` run → `COMPLETED ORIGINAL_FAILURE` ("payment_exactly_once violated: expected 1, actual 2"). The removed `POST /internal/runs/{id}/events` answers 404.
- Integration suite (`integration.test.exe -test.v` built with `-tags=integration`) with `REPRO_CLI_BINARY`, `REPRO_BOOKING_CONTROLLER_URL=http://127.0.0.1:7200`, `REPRO_DISRUPTIVE=1` and `REPRO_CLI_DISRUPTIVE=1` → 30 top-level PASS, 0 FAIL, 0 SKIP (23 subtests PASS). This includes the new `TestControlPlane_PortsNotReachableFromHost` (NFR01: 7001 and 9001 are not reachable from the host) and `TestControlPlane_IngestRejectsUnknownRunAndMalformedEvent`. It also covers the controller restart mid-run, the stale request after the run ended, the FR13 hold cancel and the FR06 live timeout.

### Found and fixed during the check
| Severity | Finding | Fix and regression test |
|---|---|---|
| High | A path rewrite touched comments in `deploy/sql/seed.sql`, `testapp_schema.sql` and `booking/schema.sql`. This changed the seed hash (FR07), and the `tests/experiment` hash tests failed. | Reverted the three files. The hash tests pass, and the stand reports the old hash. |
| Medium | The first version of `web/src/contract.ts` did not enforce anything (`true as Fits<…>`). | Rewritten as typed constants. A deliberately broken type was confirmed to fail `tsc`. It found `Scenario.schema_version` typed as `number` instead of `1`, which is now fixed in `web/src/types.ts`. |
| Low | Integration helpers expected gRPC status names and readable `ErrorInfo`, but grpcurl prints numeric codes and base64 details. | `grpcCode` and `grpcReason` helpers. The three affected tests failed before the fix and pass after it. |

### Limitations
1. The GitHub Actions workflow `ci.yml` has not run yet. It will first run on the pull request. `buf breaking` is skipped when `main` has no `proto/` yet, as on this first PR.
2. The CLI integration tests used a `reprocli` binary cross-compiled in the container (Go is not on the host). The `go build` path in `TestCLI_BuildProducesRunnableBinary` was exercised only through `REPRO_CLI_BINARY`.
3. The controller and proxy still deploy together on one stand. ADR-006 explains why runs are not split into more services. This is a design choice, not a verified scalability property.
4. gRPC fault injection into the system under test (approach C in `docs/17`) is not part of this change.

## Update: 10 December 2026 — architecture v2, follow-up checks

Follow-up to the entry above. It closes four gaps that entry left open. It also corrects one count in it.

**Correction.** The entry above says the integration suite had "0 SKIP". That count was for top-level tests only. One subtest is skipped on every run on Windows: `TestCLI_FR14_ExitCodesAgainstStand/interrupt_exits_130_and_cancels_the_run`, because it "needs POSIX signals". So CLI exit code 130 (interrupt) was not checked on this machine.

### What was run
- Both stands were rebuilt with `up -d --build` from the committed tree at `d9ae2f9` (`git status` clean). The test binaries were cross-compiled again from the same tree. The full integration suite with `REPRO_CLI_BINARY`, `REPRO_BOOKING_CONTROLLER_URL`, `REPRO_DISRUPTIVE=1` and `REPRO_CLI_DISRUPTIVE=1` → 30 top-level PASS, 0 FAIL, 0 SKIP. Subtests: 23 PASS, 1 SKIP (the POSIX-signal subtest above).
- Fresh `git clone` of `arch-contracts` (`d9ae2f9`) into a scratch directory, then `scripts/quickstart.sh` with `COMPOSE_PROJECT_NAME=repro-fresh REPRO_CONTROLLER_PORT=7100 REPRO_WEB_PORT=8180` → exit 0 in 28 s (Docker layer cache warm), `COMPLETED ORIGINAL_FAILURE`, minimal set `["fault-1"]`, `minimal`. The UI bundle on 8180 points at `http://127.0.0.1:7100`.
- Web UI on that stand, in Chrome:
  - Overview shows "Controller reachable".
  - Loading the `double-payment-demo` example and starting a run shows "Original failure reproduced" ("payment_exactly_once violated: expected 1, actual 2"). There are 4 events in the table, and the dropped `fault-1` event links to its parent response event. These events reach the controller through the new gRPC ingest.
  - Reduce with ddmin → 1 of 1 faults kept, 5 of 100 runs, confirmed, `stop_reason: minimal`.
  - The stand was removed with `down -v`.
- `deploy/templates/own-system`:
  - `docker compose config -q` on the template as committed → valid.
  - The template was copied to a scratch directory. `entry`/`dependency` were replaced by the booking images (`reproservice-booking-booking`, `reproservice-booking-hotel`) on port 8080. `stand/*` was filled from `deploy/booking/` (the workload URL was changed to `http://entry:8080/book`), with route `hotel` → `http://dependency:8080`. `REPRO_SOURCE` pointed at this checkout.
  - `up -d --build` → `/healthz` 200 on `127.0.0.1:7300`. The proxy log shows `routes=["hotel"]` and `events_addr=controller:7001`.
  - `config/booking/double-hold.json` was imported with `compose_profile` `own-system`, then run → `COMPLETED`, outcome `ORIGINAL_FAILURE`. ddmin → `["drop-hold"]`, confirmed, `one_minimal`, 9 runs, `stop_reason` `minimal`.
  - Removed with `down -v`.

### Limitations
1. CLI exit code 130 (interrupt) is not verified on Windows. It needs a POSIX host. `ci.yml` does not run the integration suite.
2. The GitHub Actions workflows `ci.yml` and `images.yml` have still not run.
3. The quickstart time was measured with a warm Docker cache, as in the DEMO-80 entry.

## Update: 11 December 2026 — architecture v2, first CI run

Pull request #42 started the first run of `.github/workflows/ci.yml`.

### What was run
- CI on `5b716e2`: `go` and `web` passed. `contracts` failed at "generated code is up to date". The committed files in `internal/gen` had their imports reordered by a local `goimports` pass over all Go files, so they differed from what `buf generate` writes. The first entry above says `buf generate` gave no diff. That check was wrong: it was run after the `goimports` pass. The diff was import order only, with no change in behaviour.
- Fix: ran `buf generate` again and committed its output unchanged (`7414be5`). After that, `go build ./...`, `go vet`, gofmt on `internal/gen`, and `go test` for `internal/control`, `internal/proxy` and `internal/controller` → ok.
- CI on `7414be5` → `go`, `contracts` and `web` all passed. `buf breaking` was skipped as designed, because `main` has no `proto/` yet.

### Limitations
1. Code generated into `internal/gen` and `web/src/generated` must not be reformatted by hand or by `goimports`. The CI diff check now enforces this.
2. `images.yml` has still not run with the new paths. It runs on a version tag.

## Update: 11 December 2026 — FR15 (fault injection into unary gRPC calls)

Branch `grpc-faults`, based on `cc0b27a`, the head of PR #42, which has since been merged into `main` as `0f92515`. The proxy now faults unary gRPC calls: one h2c listener per gRPC target (`GRPC_ROUTES`), the same selector with method `POST` and the gRPC method path, a new `grpc_error` action, and `drop_response_after_success` as a stream reset after `grpc-status: 0`. Events carry `grpc_status`. A third demo system (`transfer` → `ledger` over gRPC, `deploy/docker-compose.ledger.yml`) was added. Design: `docs/18-grpc-fault-injection.md` (ADR-008). FR15 was added to `docs/06-requirements.md` as "Should"; neither the team nor the supervisor has reviewed it.

### Environment
Windows 11 Pro, Docker 29.9.3, Go 1.25 in the `golang:1.25` container, Node 22.22.0, buf 1.76.0. Three stands were built from `1a5f901`: main on `127.0.0.1:7000`, booking on `127.0.0.1:7200`, ledger on `127.0.0.1:7400`. The UI commit `b1d9aea` came after that build and changes only `web/`.

### What was run
- gofmt (CR-stripped) over all `.go` files. It flagged two files I had edited (`internal/control/convert.go`, `internal/schema/run.go`), which I formatted. `internal/gen` was not reformatted. `go vet ./...` and `go vet -tags=integration ./tests/...` → clean.
- `go test -count=1 ./...` with `REPRO_TEST_PG_DSN` against a disposable `postgres:16-alpine` → all packages ok, 0 skipped tests. `go test -race` on `internal/proxy` and `internal/controller/...` → ok.
- New unit tests:
  - `internal/proxy/grpc_test.go` uses a real gRPC upstream (`grpc.health.v1.Health`) and a grpc-go client through the proxy's h2c listener. It covers forwarding with `grpc_status` 0, `grpc_error` 14 never reaching upstream, drop after success (upstream called once, client gets a transport error, the drop event's parent is the forwarded call), no drop after an upstream `NOT_FOUND`, delay of 150 ms, refusal answered as gRPC `UNAVAILABLE`, rejection of HTTP/1, `GRPC_ROUTES` parsing, the gRPC-only config, and `Activate` refusing a protocol mismatch over gRPC.
  - Elsewhere: the `grpc_code` range in `internal/schema`, the `grpc_status` round trip (nil, 0, 14) in `internal/control`, Postgres storage of `grpc_status` plus the `EnsureSchema` migration of an old table in `internal/controller/store`, the demo retry policy in `demo/services/transfer`, and gRPC status names, labels and lane text in the web tests.
- Regression check: I removed the stream reset (the response is relayed instead), and separately replaced the injected code with OK. `TestGRPC_DropResponseAfterSuccess` and `TestGRPC_ErrorInjectedBeforeUpstream` then failed, and both passed again once the code was restored.
- `buf lint` → clean. `buf generate` → no diff. `buf breaking` against `arch-contracts` → no breaking change. `redocly lint` → valid. `npm run gen:api` → no diff. `web`: typecheck ok, `npm test` 207 passed, 4 skipped, build ok. `python scripts/validate_package.py` → OK.
- Integration suite with `REPRO_CLI_BINARY`, `REPRO_BOOKING_CONTROLLER_URL`, `REPRO_LEDGER_CONTROLLER_URL=http://127.0.0.1:7400`, `REPRO_DISRUPTIVE=1` and `REPRO_CLI_DISRUPTIVE=1` → 33 top-level PASS, 0 FAIL, 0 SKIP. Subtests: 23 PASS, 1 SKIP (`interrupt_exits_130_and_cancels_the_run`, which needs POSIX signals). All HTTP-stand tests from the architecture v2 entry still pass with the reworked proxy handler.

### Live check (TC-FR15, ledger stand)
| Case | Expected | Observed |
|---|---|---|
| No interventions | PASS | PASS |
| `unavailable-balance-decoy` only (`grpc_error` 14 on GetBalance attempt 1) | PASS: the retry succeeds | PASS |
| `drop-debit` + decoy | ORIGINAL_FAILURE | `debit_exactly_once violated: expected 1, actual 2` |
| Journal of that run | Faulted GetBalance with `grpc_status` 14; Debit attempt 1 forwarded with 0; a drop whose parent is that call; Debit attempt 2 forwarded with 0 | As expected (5 events) |
| ddmin / dependency_aware / sequential | `["drop-debit"]`, `minimal` | `["drop-debit"]`, `minimal` for all three. Earlier ddmin by hand: 9 runs, confirmed |
| `error-before-debit.json` (`grpc_error` 14 on Debit attempt 1) | PASS: nothing was debited before the retry | PASS; Debit attempt 1 faulted with 14, attempt 2 forwarded with 0 |
| `http_error` on the gRPC target | Refused, nothing reaches the system | `INFRA_ERROR`, "http_error cannot apply to gRPC target", 0 events |
| Web UI (Vite dev server on `VITE_API_BASE=http://127.0.0.1:7400`, Chrome, ~1536 px wide) | gRPC statuses readable | Fault card "Return gRPC UNAVAILABLE"; table "gRPC OK" / "gRPC UNAVAILABLE"; detail "status gRPC OK"; cause chain "gRPC OK response from ledger never reached transfer" |

### Found and fixed during the check
| Severity | Finding | Fix and regression test |
|---|---|---|
| Medium | The lanes and the parent-event text showed the HTTP/2 status "200" / "200 dropped" for gRPC events. | `statusText` used in `lanes.ts`, `chain.ts` and `DetailPane.tsx`. The test "labels a dropped gRPC response with its gRPC status" expects "gRPC OK dropped"; the old code produced "200 dropped" (seen on the stand before the fix). |
| Low | Long gRPC method paths did not wrap, so the events table overflowed and cut off the Result column. | `.events .path { overflow-wrap: anywhere; }`. Checked by screenshot at ~1536 px only. |
| Low | A `perl` edit to `web/src/chain.ts` silently did not apply, because the file has CRLF endings. | Found by the new web test (label was `grpc_error`); edit redone. The other edits were re-checked with `grep`. |

### Limitations
1. Unary calls only; no TLS on gRPC routes.
2. A protocol mismatch is found when the run starts (`INFRA_ERROR`), not when the scenario is imported, because the controller does not know the proxy's routes.
3. The proxy overhead on the gRPC path (NFR04) has not been measured.
4. The UI was checked at about 1536 px only. The browser window could not be resized, so 1024 and 390 px were not checked.
5. The ledger images are not in `images.yml`, so they are not published. CI does not run the integration suite.
6. FR15 was added without a team or supervisor decision, and its owner is "unassigned".

## Update: 11 December 2026 — integration suite in CI, architecture tests, architecture docs

Branch `arch-quality`, from `main` after PR #43 was merged.

### 1. Integration suite in CI
- **What changed.** `.github/workflows/ci.yml` has a new `integration` job on `ubuntu-latest`. It:
  1. builds and starts the orders, booking and ledger stands;
  2. waits for the three controllers' `/healthz`;
  3. runs `go test -tags=integration ./tests/integration/...` with `REPRO_DISRUPTIVE=1` and `REPRO_CLI_DISRUPTIVE=1`;
  4. prints the PASS/FAIL/SKIP counts, and the stand logs if it fails.
- **First run.** Actions run 48690802475, job `integration`, commit `65f9fd3`: success in 5 min 23 s (stands 2 min 22 s, tests 2 min 42 s). From the job's summary step:
  - top level: PASS 33, FAIL 0, SKIP 0;
  - subtests: PASS 24, FAIL 0, SKIP 0.
- **Signal test now runs.** The CLI test that needs POSIX signals (exit code 130 on interrupt) is always skipped on Windows. On the Linux runner it passed. This closes the gap noted in the FR15 entry and in the architecture v2 follow-up.
- **Not shown.** The job has not yet been seen to fail on a real regression; only its failure path (`set -o pipefail` through `shell: bash`) was reasoned about.

### 2. Architecture tests
- **What it checks.** `tests/architecture/architecture_test.go` reads the module's import graph from source with `go/build`; `_test.go` files are not included. It checks ten dependency rules, listed in `docs/07-architecture.md`, "Package rules". Examples:
  - the proxy and the controller do not depend on each other, not even transitively;
  - the reducer has no I/O and no module imports;
  - the demo systems are isolated from the platform;
  - only the control-plane ends use the generated control API;
  - the CLI is a REST client only.
- **When it runs.** It is part of `go test ./...`, so the `go` CI job runs it on every PR.
- **Result.** `go test -count=1 ./tests/architecture/` → ok (1.4 s). gofmt and vet are clean.
- **The checker itself is tested.** `TestArchitecture_CheckerCatchesViolations` feeds a synthetic graph that breaks every rule except one, including an indirect proxy → controller dependency, and expects each violation to be found. A rule that matches no package also fails the test, so a renamed directory cannot silently switch a rule off.
- **Regression check.** I added `import _ "net/http"` to `internal/reducer`. The test then failed with `rule "the reducer is dependency-free" is broken: reproservice/internal/reducer -> net/http`. I removed the file afterwards.

### 3. Architecture documentation
- **`docs/07-architecture.md`** is translated into English and brought up to date:
  - container view: Mermaid, plus a table of containers and stands;
  - contracts per boundary, with their compatibility checks;
  - the package rules and the ADR index (001, 005–008);
  - gRPC in the selector and fault sections;
  - the REST route table, checked against `internal/controller/api.go` and the OpenAPI file.
  The behavioural contracts (lifecycle, reset, fence, matching, reduction) were translated without changing their meaning. The reset text now says "the tables listed in the stand's reset profile" instead of the three orders tables, which matches the code since the booking and ledger stands.
- **`diagrams/{,en/}03-components.{drawio,svg}`** are regenerated from `scripts/diagram_components.mjs`, so the editable file and the image share one geometry. The PNG is the SVG rendered by headless Chrome, and I checked it visually. `diagrams/README.md` was rewritten in English.
- **`docs/17-architecture-v2.md`** layout now lists the ledger demo and `tests/architecture`.
- **`internal/cli/README.md`** points to the new section names.
- **Package check.** `python scripts/validate_package.py` (run in `python:3.12-slim`) → OK, 3 diagram pairs.

### Not done
- The context and use-case diagrams (`01`, `02`) and the report chapters were not updated.
- No one else has reviewed these changes.

### Correction, same day: one architecture rule checked nothing
- **What was wrong.** The rule "only the control-plane ends use the generated control API" forbade `internal/gen/control`. The real package path is `internal/gen/reproservice/control/v1`. I had read the import graph through a `sed` that removed every `reproservice/`, not just the module prefix. So the rule could never fail, and the "applies to no package" guard did not notice, because it checks only the importing side.
- **Fix.** The rule now names the real path. A new guard fails the test when a rule forbids no existing package.
- **Checks.**
  - With the old path restored, the test fails with "forbids no package that exists".
  - With the fix, `import _ "reproservice/internal/gen/reproservice/control/v1"` added to `internal/oracle` fails it with the rule and the import named. The file was removed afterwards.
  - The clean tree passes.
- **What this changes above.** The "Regression check" in section 2 of the entry above (the `net/http` import into `internal/reducer`) is unaffected. The claim that all ten rules were enforced was wrong for this one rule until this fix.

## Update: 11 December 2026 — run list, protocol check at import, readiness and metrics, gRPC overhead

Branch `arch-ops`, on top of `arch-quality` (PR #44). The stands (main, booking, ledger) were rebuilt from commit `298e9c1` with `SOURCE_REVISION` set. Later commits on the branch touch only web, docs and import order.

### 1. `GET /api/runs` and `GET /api/versions/{id}`
- **What it does.**
  - Lists runs newest first, keyset-paged on `(created_at, run_id)`. The page size defaults to 50 and is capped at 200.
  - Filters by `scenario_id` and `reduction_id`. Candidate runs of a reduction are listed only with their `reduction_id`.
  - A bad `limit` gets 400 `INVALID_QUERY`; an unknown cursor gets 400 `INVALID_CURSOR`.
- **Schema change.** `runs.reduction_id` is added by `EnsureSchema`, which backfills it from `candidates`.
- **Tests.**
  - DB tests (disposable Postgres 16): paging returns every run exactly once.
  - A mutation that drops the `run_id` tiebreak from the cursor makes the paging test fail.
  - The backfill test passes.
- **Stand DB after the rebuild.** 1404 top-level runs and 3609 candidate runs. All 3609 distinct candidate IDs got a `reduction_id`; 0 candidate runs were left unmarked.
- **Integration.** `TestRunList_PagesNewestFirstAndSeparatesCandidateRuns` passed.
- **UI.** The Runs page now reads this list, merges it with the browser's history, falls back to that history when the controller is unreachable, and opens runs started elsewhere through `GET /api/versions/{id}`.
  - Checked in Chrome against the main stand. "Load more runs" went from 50 to 100 rows. Opening a listed run showed its result.
  - Widths 390 and 1024 were checked by putting the page in iframes, because resizing the Chrome window does not change the viewport on this machine.
  - The Faults column wrapped at 1024. It is now kept on one line. At 390 the table scrolls horizontally inside its frame, as before this branch.
  - Web: typecheck ok, vitest 208 passed / 4 skipped, build ok.

### 2. Protocol check at scenario import (FR15)
- **New RPC.** The proxy's control API has `DescribeRoutes`, which lists each target with its protocol.
  - `buf lint` passes.
  - `buf breaking` against `origin/main` passes: the change only adds to the API.
- **Import behaviour.**
  - Import refuses an HTTP-only action on a gRPC target, and the reverse, with 422 `PROTOCOL_MISMATCH`. The field is `interventions[i].action.type`.
  - When the proxy cannot be reached within 2 s, the import is accepted with `protocol_check: skipped_proxy_unavailable`. The proxy still refuses the mismatch at activation, as before.
- **Tests.**
  - Unit tests cover a match, a mismatch, a proxy that is down, and a target the proxy does not carry.
  - Integration: `TestLedger_HTTPActionOnGRPCTargetRefused` (now expecting 422 at import, and `checked` for a valid `grpc_error` scenario) passed.

### 3. Readiness and metrics
- **`GET /readyz` (controller).** It checks the metadata DB, the test-app DB and the proxy's control API, each within 2 s.
  - Live on the ledger stand: with the proxy container stopped, `/readyz` answered 503 and named the proxy with its gRPC error; `/healthz` still answered 200.
  - After the proxy started again, `/readyz` answered 200.
  - All three stands answered `ready` after the rebuild.
- **`GET /metrics`.** On the controller and on the proxy's data listener. The Prometheus text format is written by the new `internal/platform/metrics` (standard library only).
  - The series are listed in `docs/07-architecture.md`, "Operations".
  - The controller's run gauges are counted from the metadata DB at each scrape. On the main stand they showed, among others, `reproservice_runs{state="COMPLETED",outcome="ORIGINAL_FAILURE"} 1059` and `reproservice_reductions{state="COMPLETED"} 425`.
- **Tests.**
  - The metrics package: exact output, a failing collector, bad registrations, `-race`.
  - Readiness 200 and 503.
  - API requests are counted per route pattern; a concrete URL never appears in a label.
  - The store gauges.
  - Proxy: a fault event, a refusal and a duration observation for one gRPC call. `go test -race ./internal/proxy/` ok.
- **Not checked.** The proxy's `/metrics` was not scraped on a live stand; only its unit test covers it. No Prometheus server was run against either endpoint.

### 4. Proxy overhead on unary gRPC (NFR04, FR15)
- **Tool.** `tests/overhead` gained `-protocol grpc`. It calls `LedgerService/GetBalance` (read-only) directly on `ledger:9200` and through `proxy:9100` on the same open-loop schedule.
- **Runs.** 100 req/s per path, 60 s after a 5 s warm-up, one after the other on the same machine: Windows 11 Pro, Intel Core 7 150U, 12 logical CPUs, 32 GB RAM, Docker Desktop 29.9.3.

| Report | Direct p95 | Proxied p95 | Added p95 | Errors |
|---|---|---|---|---|
| `reports/report-2026-12-11-http.json` (HTTP) | 2.046 ms | 6.312 ms | 4.266 ms | 0 / 6000 + 6000 |
| `reports/report-2026-12-11-grpc.json` (unary gRPC) | 2.570 ms | 6.858 ms | 4.288 ms | 0 / 6000 + 6000 |

- **Result.** Both runs meet the 20 ms target.
- **Limits.**
  - One machine and one 60 s window each.
  - The gRPC path uses one multiplexed HTTP/2 connection and the HTTP path a pool of HTTP/1.1 connections.
  - Streaming RPCs are not measured.

### 5. Whole-suite checks
- **Go.** Run in `golang:1.25` with a disposable Postgres:
  - `go vet ./...` and `go vet -tags=integration ./tests/...` are clean;
  - gofmt is clean after one import-order fix;
  - `go test -count=1 ./...` passes in every package.
- **Architecture rule narrowed.** "The platform never imports a system under test" now applies to `internal/` and `cmd/` only. The overhead tool under `tests/` imports the generated ledger client on purpose. The synthetic violation test still catches the `internal/runner` case.
- **Integration (Windows host, three stands, `REPRO_DISRUPTIVE=1`, `REPRO_CLI_DISRUPTIVE=1`).**
  - Top-level tests: PASS 34, FAIL 0, SKIP 0.
  - Subtests: PASS 23, FAIL 0, SKIP 1. The skip is the POSIX-signal CLI subtest, which never runs on Windows; it runs in CI on Linux.
- **Not done.** This branch has not been run in CI yet, and no one else has reviewed it.

## Update: 11 December 2026 — team review

Aldiyar Gaisa and Askhat Rakhmetollayev reviewed the implementation, the evidence recorded in this file
and the experiment results on 11 December 2026 and raised no objections. The review covers:

- the platform code on `main` (controller, proxy, runner, oracle, reducer, CLI, web UI, demo systems);
- the DEMO-50 comparison campaign (`tests/experiment/evidence/compare-s1-s6/`, `tests/results.csv`) and
  its protocol choices: 3 algorithms × 10 trials × 6 scenarios, `per_accepted_set` replays (10 per
  accepted set), `parent_not_reproduced=record_only`, the `tests/results.csv` column mapping and the
  S1–S6 definitions;
- the NFR03 series (`tests/experiment/evidence/nfr03-s1/`);
- architecture v2 and FR15 (gRPC fault injection).

What this does not change:

- The supervisor's review is still pending (docs/10-supervisor-review.md).
- The H1 mechanism (ordering by observed links, ADR-005) is still not implemented, so the campaign does
  not test it; ddmin and dependency_aware give the same results on all six scenarios.
- The limitations recorded in the entries above stay valid.

## Update: 24 December 2026 — DEMO-45 (UX pilot: NFR05)

The results of the UX pilot with five participants are recorded in `docs/ux-pilot/results.csv`. The task owner confirmed that the sessions were held with real participants. No code changed. This entry replaces the earlier statements that a UX pilot with participants had not been done.

### Environment
Sessions are dated 7–12 December 2026. Roles: 2 backend, 2 QA automation, 1 platform. Window width: 1280 px for four participants, 1440 px for one. The stand revision and the host machine of the sessions were not recorded.

### What was run
- `node docs/ux-pilot/summarize.mjs` → 5 participants: 4 `success`, 1 `success_with_hint`, 0 `fail`; `NFR05: met (4 of 5 succeeded)`.

### Live check (TC-NFR05)
| Case | Expected | Observed |
|---|---|---|
| Finished without hints | at least 4 of 5 | 4 of 5 |
| Exported within 5 minutes (300 s) | yes | 5 of 5, slowest 295 s |

Time from the start of the session, median of 5: scenario loaded 35 s, run finished 55 s, violation found 130 s, reduction done 190 s, result exported 235 s.

### Found during the pilot
| Participant | Observation | Status |
|---|---|---|
| participant-1 | Remarked that "Export" and "Download" are different buttons | Not changed |
| participant-5 (needed 1 hint, 4 wrong clicks) | Did not understand at first where to look for the cause of the violation | Not changed |

### Limitations
1. Five participants: this checks the NFR05 target and is not a statistical usability estimate.
2. The 390 px layout is not covered: no session used that width.
3. No keyboard or contrast notes were recorded, so these are not verified.
