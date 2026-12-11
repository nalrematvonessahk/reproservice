# DEMO-54: cross-review of the backend (runner, oracle, reducer; FR02, FR06, FR08, FR09, NFR06)

Reviewer: Askhat. Date: 17 November 2026. Author of the reviewed code: Aldiyar. The remarks need to be discussed with the author. The backend code did not change in this branch.

## What was checked and how

| Check | Result |
|---|---|
| Reading `src/runner`, `src/oracle`, `src/reducer`, `src/controller` (api, orchestrator, store) | done, references below |
| Unit tests of `internal/schema`, `src/reducer`, `src/proxy` | pass. Run in a throwaway copy with `go 1.24` in `go.mod`, because the 1.25 toolchain cannot be downloaded in this environment; `go.mod` itself did not change |
| Probe tests of the reducer on a simple executor (remarks 1 and 2) | done in a throwaway copy, not added to the repository |
| Integration tests `-tags=integration` and the Docker stand | **not run**: Docker Compose and Go 1.25 are needed |
| Tests for `runner`, `oracle`, `orchestrator`, `api` | missing (see DEMO-55). *Addendum 28 November 2026: closed for `oracle` in DEMO-55 — isolated unit tests of the query path, see VERIFICATION.md, section DEMO-55.* |

Remarks 3–9 are based on reading the code and were not confirmed by a run on the stand; each says so.

## Compliance with the requirements

| Requirement | Assessment | Basis |
|---|---|---|
| FR02 Stand reset before a candidate | Met in the code | `executeOnce` calls `runner.Reset` on every cycle, a reset error stops the run (INFRA_ERROR). Caveats: remark 7 |
| FR06 Invariant check | Partly met | Remark 3: zero payments counts as a violation |
| FR08 Reduction (same scenario, validation, budget) | Partly met | One entry point `reducer.Reduce`, one budget and one check of the original set. Remarks 1, 2 |
| FR09 Stopping a run | Partly met | Cancelling an ordinary run exists; cancelling a reduction does not (remark 4) |
| NFR06 Budget of 100 runs or 10 minutes, confirmations included | Met | Probe test: `MaxRuns=5` counted 5 runs including three confirmations; `MaxDuration=0` gave `BUDGET_EXHAUSTED_SECONDS`. A small inaccuracy: remark 9 |

## Remarks

1. **Confirmed by a run. `sequential` reports itself as `ddmin`.** `finish` in `src/reducer/ddmin.go:121` picks `algo` only by the `dependencyAware` flag, and `sequentialRemoval` always passes `false`. Probe test: `sequential` requested, `Algorithm = "ddmin"` in the result. The API returns this field (`src/controller/api.go`) and the UI shows it. If the results of the DEMO-50 experiment are grouped by this field, the `sequential` data will land in the `ddmin` group. Fix: pass the algorithm name to `finish`.
2. **Confirmed by a run. Repeated runs of the same candidates, no cache.** Reducing a set of 4 interventions where all 4 are needed took 16 runs; the candidates `[a b]` and `[c d]` ran twice each (a subset, then its complement at n=2). `docs/15-reducer-decision.md` promises a shared cache for all methods; the code has none. The repeats spend the budget and distort `runs_used`, whose comparison the research question is built on. Fix: memoisation by the sorted set of IDs within one `Reduce` call, the same for all algorithms.
3. **Not run. Zero payments counts as the original violation.** `oracle.go:47` sets `Violated: count != 1`. If the checkout request did not reach payments (service unavailable, `http_error` before payments), `count = 0`, `Violated = true`, and `executeOnce` returns `ORIGINAL_FAILURE`. The `OTHER_FAILURE` branch (`orchestrator.go:142`) requires `!Violated`, so it is unreachable for this case. This is exactly the risk from `docs/09-team-plan.md`: "OTHER_FAILURE passes as the original". For a double payment `count > 1` is enough; the case `count = 0` with a checkout error must give `OTHER_FAILURE`. An integration test for this case is needed.
4. **Not run. Cancel does not cover a reduction (FR09).** A reduction runs synchronously inside the `reduceRun` HTTP request and uses `r.Context()`. `Orchestrator.Cancel` looks for a cancel only for the main run, and `cancelRun` (`api.go:146`) answers `cancel_requested` anyway without checking the result. The constant `StopCancelled` in `reducer.go:48` is never returned. FR09 requires: "Cancel stops new candidates".
5. **Not run. The seed hash and the image digests are not checked (ADR-002).** `Runner.SeedHash` is only logged at start (`controller/main.go`); all the scenario examples have `seed_hash = "TO_BE_COMPUTED"`, `image_digests = {}`. A replay in another environment is not blocked, although ADR-002 requires it.
6. **Not run. The checkout timeout does not stop the request.** `runCheckoutWithTimeout` (`orchestrator.go:154`) returns an error after 15 s, but the goroutine with `sut.Checkout` keeps running, and no context is passed into it. The oracle can read the `payments` table while the request is still writing. The `TIMEOUT` outcome is unreachable: a timeout becomes `OTHER_FAILURE` (or `ORIGINAL_FAILURE` with remark 3). `src/controller/README.md` already admits that `TIMEOUT` and `INAPPLICABLE` are unreachable.
7. **Not run. Stand reset.** `TRUNCATE` in `runner.go:56` without `RESTART IDENTITY`; after the reset only the services' HTTP checks (`verifyHealth`) run, the DB state and the seed hash are not compared, although `docs/07-architecture.md` says "the seed hash and the health checks are compared".
8. **Not run. Event pagination.** `api.go:125` turns the cursor into `time.UnixMilli`, while the query uses `created_at > $2` with microsecond precision (`store.go`); the last event can come again. The cause needs to be confirmed on the stand.
9. **Minor.** (a) In `finish` any `confirm` error becomes `BUDGET_EXHAUSTED_RUNS`, even if the time ran out. (b) An unknown algorithm gives 500 `REDUCE_FAILED` instead of 400. (c) `reduceRun` does not check the state of the original run. (d) The 3/3 confirmation runs only for the final set; if `docs/07-architecture.md` meant every accepted candidate, this is a discrepancy.

## Proposed decision

Remarks 1–4 should be fixed before the experiments (DEMO-50, DEMO-43) start: they affect which data ends up in `tests/results.csv`. Remarks 5–9 can be tracked as separate tasks. Remarks 3, 4 and 6 need tests on the stand, which were not run in this check.
