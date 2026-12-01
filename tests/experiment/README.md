# Experiment harness (DEMO-50)

Runs reduction trials against the live Docker Compose stand through the controller's
public API and records every attempt append-only. It is the infrastructure for
tests/EVALUATION.md; it does **not** decide the open protocol questions (scenario set,
algorithms, 120 vs 180 trials, replay policy, what to do when the parent run does not
reproduce). Those are config inputs, and they have no defaults.

It never writes `tests/results.csv`. How campaign records map onto the protocol's
`results.csv` columns is still a team decision.

## Requirements

- Go (as in `go.mod`), Docker with Compose v2.24+ (for `!override`), and `git`.
- Run every command from the repository root; the harness refuses other directories.
- The stand must be running. For pilot and official campaigns it must also be built from
  a clean, committed tree with `SOURCE_REVISION` (see below).
- Unix-like host for crash-safe locking (`flock`). On other systems a lock file must be
  removed by hand after a crash.

## Stand

On macOS, AirPlay Receiver listens on `*:7000`, so the controller is published on another
loopback port with the opt-in override `deploy/compose.local-port.yml` (default 7100).
Images are labelled with the source revision they were built from:

```
SOURCE_REVISION=$(go run ./tests/experiment revision) \
  docker compose -f deploy/docker-compose.yml -f deploy/compose.local-port.yml up -d --build
```

`revision` prints the HEAD commit, with `-dirty` appended when the tree has uncommitted
changes. A build without `SOURCE_REVISION` is labelled `unknown`.

Pilot and official campaigns accept only images whose label equals the recorded commit
exactly (`image_provenance: match`). Debug campaigns record the mismatch and run.

## Commands

```
go run ./tests/experiment run      -config tests/experiment/configs/debug-smoke.json [-dry-run] [-max-trials N] [-retry-infra] [-base-url URL]
go run ./tests/experiment verify   -dir tests/experiment/out/debug/debug-smoke
go run ./tests/experiment csv      -dir tests/experiment/out/debug/debug-smoke
go run ./tests/experiment revision [-out-dir DIR]
```

Exit codes:

| Code | Meaning |
|---|---|
| 0 | OK |
| 1 | Bad config, arguments or campaign state; stand or campaign in use by another harness process |
| 2 | Preflight failed (wrong process on the port, stand not running, seed mismatch, drift from the campaign manifest, dirty tree or unproven images in pilot/official) |
| 3 | Campaign aborted between trials (environment changed) or interrupted |
| 4 | `verify` found integrity problems |

## Config

```json
{
  "mode": "debug | pilot | official",
  "campaign": "lowercase-name",
  "base_url": "http://127.0.0.1:7100",
  "scenarios": ["path/to/scenario.json"],
  "algorithms": ["ddmin", "dependency_aware"],
  "trials": 10,
  "replay": { "policy": "none | per_trial | per_accepted_set", "count": 30 },
  "parent_not_reproduced": "reduce | record_only"
}
```

Optional operational fields, with their defaults:

- `out_dir`: `tests/experiment/out`
- `compose_project`: `reproservice`
- `seed_file`: `deploy/sql/seed.sql`
- `reduce_timeout_seconds`: 900 (≥ 660, because the budget is up to 600 s and the controller cancels a reduction whose client disconnects)
- `run_timeout_seconds`: 60

Unknown fields are rejected.

**Campaign identity.** The identity is a hash over mode, campaign, scenario paths and
content hashes, algorithm list and order, trials, replay policy, `parent_not_reproduced`
and the seed file. Resuming with a different identity is refused. Base URL and timeouts may
change between sessions; every session and every trial record stores them.

**`parent_not_reproduced`.** This decides what happens when the parent run (all
interventions) does not end in ORIGINAL_FAILURE:

- `reduce`: reduce anyway. The reducer re-verifies the full set itself, so typically `ORIGINAL_NOT_REPRODUCED`.
- `record_only`: record the parent outcome and set `reduction_skipped`. No reduction is started and no counts are reported.

## Modes

| | debug | pilot / official |
|---|---|---|
| Scenarios | only `"kind": "experiment-debug"` | any scenario except `experiment-debug` |
| Scenario `seed_hash` | real hash, or the placeholder (recorded as `placeholder`) | must equal the stand's seed |
| Git tree | may be dirty (recorded) | must be clean (the output directory is ignored) |
| Image provenance | recorded | must be `match` |
| Output | `out/debug/<campaign>` (gitignored) | `out/pilot/…`, `out/official/…` |

Debug scenarios live in `tests/experiment/scenarios/`. They are not evaluation scenarios,
and their results are never evaluation data.

## What one trial does

1. **Preflight, before every trial.** Any difference aborts the campaign. The checks:
   - the process on `base_url` is the controller (`/healthz` 200, and an unknown run returns the `RUN_NOT_FOUND` JSON);
   - all 7 compose services are running;
   - container IDs, image IDs, the Git commit and the seed hash equal the campaign manifest (a recreated container counts as drift);
   - the seed hash agrees in the repository file, the controller container's file and the controller's startup log;
   - the mode rules above.
2. A new scenario version, then a parent run with all interventions.
3. One synchronous `POST /api/runs/{id}/reduce`, unless `record_only` applies.
4. Cross-checks:
   - `GET /api/reductions/{id}` must equal the response;
   - every execution of the reduction is read from the metadata DB (read-only `psql` session), and their count must equal `runs_used`.
5. Replays of the confirmed set, according to the policy. Each outcome is counted separately (ORIGINAL_FAILURE, PASS, OTHER_FAILURE, TIMEOUT, INAPPLICABLE, INFRA_ERROR, RUN_WAIT_TIMEOUT).

Trial order: block *k* runs every scenario × algorithm once. Scenario order rotates by
*k*−1, and the algorithm order is reversed on even *k* (alternating baseline and variant).

Idempotency keys are `<campaign_uid>/<trial_id>/a<N>/<step>`. `campaign_uid` is random per
campaign directory, so a campaign recreated under the same name never collides with
earlier runs on the same stand.

## Trial status

| Status | Meaning | On resume |
|---|---|---|
| `COMPLETED` | The reduction reached an algorithmic end. `stop_reason` says which (`minimal`, `BUDGET_EXHAUSTED_*`, `ORIGINAL_NOT_REPRODUCED`, `UNSTABLE_ORIGINAL`); `reduction_skipped` is set for `record_only`. | Never repeated |
| `INFRA_ERROR` | The trial could not be carried out (`error_category`: parent run INFRA_ERROR/CANCELLED, `REDUCER_INFRA_ERROR`, `REDUCTION_CANCELLED`, HTTP timeout, stand busy, ...). Reduction data that exists is kept. | Final unless `-retry-infra` |
| `INTERRUPTED` | SIGINT/SIGTERM. The run in flight is cancelled on the controller. A killed process leaves a `trial_start` with no record, which is treated the same way. | Re-run as a new attempt |

Earlier attempts are never deleted. `verify` lists every unfinished attempt with its
parent run and raw files.

## Files

Layout of `out/<mode>/<campaign>/`:

| Path | Content |
|---|---|
| `manifest.json` | Identity and hash, `campaign_uid`, pinned environment (commit, container and image IDs, revisions, provenance, seed), Docker, host, plan, unavailable metrics, harness rules. Written once. |
| `attempts.jsonl` | Session starts (with base URL, timeouts, provenance), `trial_start` per attempt, campaign aborts |
| `trials.jsonl` | One terminal record per attempt. The canonical data. |
| `replays.jsonl` | Shared replay groups (`per_accepted_set`; keyed by scenario + algorithm + set) |
| `raw/<trial_id>/a<N>/` | Raw controller responses, executions, host snapshot |
| `trials.csv` | Flat view written by `csv` (derived; empty cell = not measured) |

JSONL lines are fsynced, and raw files are written atomically. A torn line is isolated,
reported as a warning on resume and as a problem by `verify`. A new attempt number never
reuses an existing raw directory.

## Concurrency

Only one harness process may use a stand at a time: an `flock` on
`$TMPDIR/reproservice-harness-stand-<project>.lock`. A second lock guards the campaign
directory. The kernel releases both when the holder exits for any reason (including
SIGKILL), so lock files left on disk do not block.

Other clients of the controller (the web UI, `tests/integration`) are not covered by the
lock. The controller's 409 STAND_BUSY prevents overlapping runs: the harness retries a 409
for up to 60 s and counts it in `stand_busy_retries`, and longer contention becomes
`INFRA_ERROR STAND_BUSY`. Do not use the stand for anything else during a campaign.

## Metrics

| Metric | Available | Source |
|---|---|---|
| Initial / final intervention count | yes | scenario; `accepted_intervention_ids` (final only when `confirmed`) |
| Executions charged to the budget, confirmations, cache hits, invalid candidates skipped | yes | reduction response; cross-checked against the metadata DB |
| Stop reason, budget exhaustion, one-minimal, unstable | yes | reduction response |
| Reduction wall time | yes | `duration_ms` (server) and `reduce_http_ms` (client) |
| Per-execution wall time (reset + checkout + oracle) | yes | `runs.updated_at - created_at`, in `executions.*`; median/max are null when there are no executions |
| Replay outcomes | yes | per policy; counts are null when no replay was performed (`skipped_reason`) |
| **Reset time alone** | **no** | not recorded by the controller; always `null` (`metrics_unavailable.reset_ms`) |
| Background processes | best effort | `ps`, load average and power state per trial (`host.json`) |

`null` means "not measured". It is never written as 0.

## Tests

`go test ./tests/experiment/` runs without Docker (in-memory fake controller and
environment; the Git checks use a temporary repository). The live smoke test uses
`configs/debug-smoke.json`.

The integration suite hardcodes `127.0.0.1:7000`. With the port override it can run inside
the controller's network namespace:

```
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go test -c -tags=integration -o /tmp/integ.test ./tests/integration
docker run --rm --network container:reproservice-controller-1 -v /var/run/docker.sock:/var/run/docker.sock \
  -v "$PWD":/repo:ro -v /tmp/integ.test:/integ.test:ro -w /repo/tests/integration docker:cli /integ.test -test.v
```

Set `GOARCH` to match the Docker host.
