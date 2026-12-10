# Evidence: DEMO-50, official comparison campaign `compare-s1-s6`

Six evaluation scenarios x three algorithms x 10 trials = 180 reduction trials, run against
the live Docker Compose stand on 9 December 2026 (06:14-07:09 UTC, 11:14-12:09 local).
Campaign UID `7d5862de939be001`. Raw files: `raw/`; canonical records: `trials.jsonl`;
flat view: `trials.csv`; `tests/results.csv` is its projection
(`scripts/results_from_campaign.py`). `verify.txt` is the harness integrity check.

## Result

- Planned 180, completed 180; INFRA_ERROR 0, INTERRUPTED 0, TIMEOUT 0. `verify`: integrity OK.
- Every trial ended `stop_reason = minimal`, `confirmed = true`; no budget was exhausted.
- Every accepted set reproduced ORIGINAL_FAILURE in all 10 replays (180/180 replays in the
  18 distinct (scenario, algorithm) groups; the other trials share their group's replay result).

| Scenario | Algorithm | Interventions before → after | Runs (median, range) | of which confirmation runs | Invalid candidates skipped | Reduction wall time, median |
|---|---|---|---|---|---|---|
| s1-lost-payment-response | ddmin | 1 → 1 | 5 (5–5) | 3 | 0 | 0.5 s |
| s1-lost-payment-response | dependency_aware | 1 → 1 | 5 (5–5) | 3 | 0 | 0.5 s |
| s1-lost-payment-response | sequential | 1 → 1 | 5 (5–5) | 3 | 0 | 0.5 s |
| s2-repeated-reservation-after-timeout | ddmin | 3 → 1 | 13 (13–13) | 9 | 0 | 42.8 s |
| s2-repeated-reservation-after-timeout | dependency_aware | 3 → 1 | 13 (13–13) | 9 | 0 | 42.8 s |
| s2-repeated-reservation-after-timeout | sequential | 3 → 1 | 14 (14–14) | 9 | 0 | 42.8 s |
| s3-inventory-error-after-payment | ddmin | 3 → 2 | 10 (10–10) | 6 | 0 | 0.7 s |
| s3-inventory-error-after-payment | dependency_aware | 3 → 2 | 10 (10–10) | 6 | 0 | 0.7 s |
| s3-inventory-error-after-payment | sequential | 3 → 2 | 12 (12–12) | 6 | 0 | 0.9 s |
| s4-delay-longer-than-retry-timeout | ddmin | 3 → 1 | 13 (13–13) | 9 | 0 | 42.6 s |
| s4-delay-longer-than-retry-timeout | dependency_aware | 3 → 1 | 13 (13–13) | 9 | 0 | 42.6 s |
| s4-delay-longer-than-retry-timeout | sequential | 3 → 1 | 14 (14–14) | 9 | 0 | 42.6 s |
| s5-two-independent-failures | ddmin | 4 → 1 | 13 (13–13) | 9 | 0 | 0.9 s |
| s5-two-independent-failures | dependency_aware | 4 → 1 | 13 (13–13) | 9 | 0 | 0.9 s |
| s5-two-independent-failures | sequential | 4 → 1 | 19 (19–19) | 12 | 0 | 1.3 s |
| s6-dependent-chain-of-three | ddmin | 3 → 3 | 6 (6–6) | 3 | 4 | 0.5 s |
| s6-dependent-chain-of-three | dependency_aware | 3 → 3 | 6 (6–6) | 3 | 4 | 0.5 s |
| s6-dependent-chain-of-three | sequential | 3 → 3 | 5 (5–5) | 3 | 2 | 0.4 s |

`Runs` is `runs_used`: every execution of the reduction, which the harness cross-checks against
the metadata database; these count against the 100-run budget. The confirmation runs are the
part of them counted in `confirmation_runs`. Wall time is the reducer's duration.

## What the data shows

1. **Within each (scenario, algorithm) cell all 10 trials are identical**: same number of
   runs, same final set. The stand and the demo SUT are deterministic, so the 10 repetitions
   show no run-to-run variability. Medians and ranges above are therefore degenerate, and
   the scenario (6), not the trial, is the unit of analysis, as the protocol requires.
2. **ddmin and dependency_aware are identical on all six scenarios** (same runs, same sets,
   including S6, where explicit `depends_on` exists). In this setting the ordering of
   candidates did not change the cost: a null effect, which ADR-005 allows as a result.
3. **sequential costs more than ddmin on four scenarios** (S2 and S4: 14 vs 13 runs; S3: 12 vs 10;
   S5: 19 vs 13), **equal on S1, and less on S6 (5 vs 6 runs)**. The baseline is better on
   S6; it also skipped 2 invalid candidates there against 4 for ddmin.
4. **The minimum is not unique** (S5, two independent failures): ddmin and dependency_aware
   ended on `s5-drop-payment-response`, sequential on `s5-drop-reservation-response`. Both are
   1-minimal; neither is a global minimum.
5. **S6 keeps all three interventions** under every algorithm: the explicit prerequisites
   (`depends_on`) make a candidate without the first one invalid. Without them the two
   reservation errors alone would probably suffice, as in S3; that was not run.
6. **Wall time is dominated by the injected delay**, not the algorithm: S2 and S4 take about
   43 s per reduction (a 3.5 s delay in about 13 runs), the others 0.4-1.3 s.

## Choices made for this campaign

These are the open protocol questions of DEMO-50. The harness has no defaults for them; this
campaign fixed them as follows, and the team has not yet reviewed them:

- **Algorithms: ddmin, dependency_aware, sequential** => 180 trials. tests/EVALUATION.md says the
  10-trial plan applies to the third baseline as well.
- **Replay policy `per_accepted_set`, 10 replays** per accepted set (nested runs are not
  treated as independent observations).
- **`parent_not_reproduced: record_only`** (never triggered: all 180 parents reproduced).
- **`tests/results.csv` mapping**: scenario=`scenario_id`, trial=`trial_index`, digest=`stand_digest`,
  seed_hash=`seed_sha256`, executed_runs=`runs_used`, invalid_candidates=`skipped_invalid`,
  elapsed_ms=`reduction_duration_ms`, outcome=`parent_outcome` (the outcome of the parent run with
  the full set), replay_successes=`replay_original_failure`.
- **Scenario definitions S2-S6**: `tests/experiment/scenarios/`. They use the demo SUT, which
  has at most four interceptable calls per checkout, so a scenario has 1-4 interventions.
  `orders` now retries a reservation once (needed by S2, S3, S5).

## Provenance

- Source commit `1284efd174ebfb495ec492d9f5ad8c363da76105`, clean tree; images built from it
  with `SOURCE_REVISION` (provenance: match). Seed SHA-256
  `9298b7a32810489c93eacc86a2d57edfd7893d529cd6b115f579e0df88756ac9`.
- Stand digest `599bf75c9ee81f5a37296f20a4943d0f9e84ca57fdba6313827f29f3a016dc05`.
- Host: Windows 11, Docker Desktop (Compose 5.7.1, server 29.9.3), 12 CPUs, 15.4 GiB for Docker.
  The harness does not capture a host snapshot on Windows (`host.json` says so), so
  background processes were not recorded.
- Harness binary built with `GOOS=windows` from commit `57db040`; the campaign commit `1284efd` only
  added the two campaign configs, so the harness code is the same. It was run from the repository root.

## Interruption

The session stopped after trial 19 of 180 (exit code 3): a file the team did not create
(a local archive) appeared untracked in the repository root, and official campaigns require a
clean tree. No trial was running, none was repeated or replaced. The file was excluded locally
(`.git/info/exclude`) and the same config was resumed (`skipped 19 already done`). See `console.txt`.

## Not done / limits

- **No fixed ("corrected") version of each scenario.** The protocol asks for one; this
  campaign reduces failures only, so FR11-style BUG/FIX comparison on S2-S6 is not covered.
- **ADR-005 trace-based ordering is not implemented.** `dependency_aware` orders candidates by
  the scenario's explicit `depends_on` only (`src/reducer/order.go`, wired in
  `orchestrator.go`). The observed-link score described in `docs/15-reducer-decision.md` does not
  exist, so this campaign does not test that hypothesis. H1 is not reformulated yet.
- One machine, one OS, one stand, one campaign. Six scenarios of at most four interventions each:
  conclusions are preliminary and say nothing about larger systems.
- Time-per-run figures include fixed injected delays and are not a performance benchmark.
