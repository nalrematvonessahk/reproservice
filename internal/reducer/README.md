# reducer

Baseline ddmin and a dependency-aware variant; owner Aldiyar.

Implemented (Go, 14 November 2026): `internal/reducer` — classic ddmin (Zeller) over the set of intervention IDs, sequential removal (baseline), a dependency-aware variant (the same ddmin logic, candidates ordered by `LeafFirstOrder`, see ADR-005: only the order, not the acceptance criterion). A shared budget (runs + seconds), a 3/3 confirmation of an accepted candidate, an `unstable` mark on fluctuation. The module does not depend on Docker/HTTP/Postgres — the algorithms are covered by unit tests with a fake Executor (`internal/reducer/reducer_test.go`) and were checked separately on the real stand through `POST /api/runs/{id}/reduce` (see tests/integration).

Update 18 November 2026 (DEMO-52, results: VERIFICATION.md):

- The original full set is confirmed 3/3 (1 trial + 3 confirmation runs) before any reduction. Every accepted candidate is confirmed 3/3; a candidate reproduced once but not 3/3 is rejected and marked Unstable; the last confirmed set is always returned.
- The budget (NFR06) is charged for every execution, including confirmations and the empty-set check; result cache hits are free (`CacheHits`). `Budget.Clamp` caps at 100 runs / 10 minutes; the first limit reached gives `BUDGET_EXHAUSTED_RUNS` or `BUDGET_EXHAUSTED_SECONDS` (an execution interrupted by the deadline is a budget stop, not an infra error). On an infra error or a cancel a partial result is returned (`INFRA_ERROR` / `CANCELLED`).
- The empty set is checked before a result is declared minimal. `OneMinimal` means 1-minimal with respect to the valid candidates and the checked conditions, not a global minimum.
- Candidate validity by the scenario's `depends_on` (`Options.Valid`) is the same for ddmin, sequential and dependency_aware; dependency_aware differs only in order (`LeafFirstOrder`). `Options.Valid` is not applied to the full set. `sequential` repeats passes until a fixed point.
- Tests: 33 top-level unit tests (`reducer_test.go` 6, `acceptance_test.go` 27, fake Executor). On the live stand: `config/scenario.example.json` — ddmin 5 runs, sequential 5, dependency_aware 5, [fault-1] accepted; `config/scenarios/multi-fault-demo.json` — ddmin 9, sequential 10, dependency_aware 9, [fault-1] accepted, the decoy dropped; the result is 3/3 ORIGINAL_FAILURE. A scenario budget of `runs=3` and `seconds=4` gave `BUDGET_EXHAUSTED_RUNS` and `BUDGET_EXHAUSTED_SECONDS`. These are single runs, not a series of trials with confidence intervals; the 9/10/9 difference on one scenario is not a conclusion about an algorithm's advantage.

The full protocol of tests/EVALUATION.md (6 scenarios × 10 trials × three algorithms with Wilson CIs) was run later as the DEMO-50 campaign (9 December 2026): `tests/experiment/evidence/compare-s1-s6/`, with `tests/results.csv` as its projection. ddmin and dependency_aware give the same results on all six scenarios; the ordering by observed links (ADR-005) is not implemented.

Contract: docs/07-architecture.md. Acceptance: docs/06-requirements.md. The UX prototype is kept separately in prototype/.
