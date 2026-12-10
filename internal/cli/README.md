# reprocli (FR14, DEMO-40)

`reprocli` runs one scenario through the controller's public API and exits with a code
that tells a CI job what happened: PASS, an invariant violation, another non-PASS
verdict, or no trustworthy verdict at all (infrastructure). It is a thin client: the
scenario is validated with the same `internal/schema` code the controller uses, and the
verdict is the controller's own outcome. Nothing is re-decided here.

Requirement: docs/06-requirements.md FR14. Run states and outcomes:
docs/07-architecture.md ("Последовательность", "Черновой API").

## Build and run

Build a binary. **Do not use `go run` where the exit code matters**: `go run` prints
`exit status N` and itself exits with 1 for every non-zero N, so every verdict collapses
into 1. `TestProcess_GoRunCollapsesExitCodes` demonstrates this.

```
go build -o "$TMPDIR/reprocli" ./cmd/reprocli        # any directory outside the repo is fine
"$TMPDIR/reprocli" run -scenario config/scenario.example.json -base-url http://127.0.0.1:7000
```

The stand must already be running (`docker compose -f deploy/docker-compose.yml up -d --build`).

### macOS port override

On macOS the AirPlay Receiver listens on `*:7000` and answers `403`, so
`127.0.0.1:7000` may not be the controller. Publish the controller on another loopback
port with the opt-in override and point the CLI there:

```
docker compose -f deploy/docker-compose.yml -f deploy/compose.local-port.yml up -d --build
reprocli run -scenario config/scenario.example.json -base-url http://127.0.0.1:7100
```

If the wrong process answers, the CLI exits 21 (`GET /healthz` returned 403) before
uploading anything.

## Flags

```
reprocli run -scenario PATH [flags]
```

| Flag | Default | Meaning |
|---|---|---|
| `-scenario` | (required) | Scenario JSON file. |
| `-base-url` | `$REPRO_CONTROLLER_URL`, else `http://127.0.0.1:7000` | Controller URL. Only `http`/`https`, no credentials, query or fragment. |
| `-timeout` | `120s` | Deadline for everything up to a terminal run state: health check, upload, run creation (including busy waiting) and polling. |
| `-poll-interval` | `500ms` | Interval between status polls and between busy retries. |
| `-request-timeout` | `10s` | Bound on every single HTTP request. |
| `-busy-wait` | `60s` | How long `409 STAND_BUSY` is retried. `0` means do not retry. |

Durations need a unit (`90s`, `2m`). Any invalid flag or argument exits 64, and the
CLI makes no HTTP request.

## Exit codes

| Code | `result` | When |
|---|---|---|
| 0 | `PASS` | Run `COMPLETED` with outcome `PASS`. Nothing else ever exits 0. |
| 10 | `VIOLATION` | `COMPLETED` / `ORIGINAL_FAILURE`: the oracle confirmed the invariant was violated the original way (e.g. double payment). |
| 11 | `OTHER_FAILURE` | `COMPLETED` / `OTHER_FAILURE`: the operation failed, or the invariant was violated in a *different* way (e.g. no payment at all). Not the bug being reproduced. |
| 12 | `TIMEOUT` | `COMPLETED` / `TIMEOUT`: the business operation did not finish within the controller's checkout timeout. Not a violation (docs/07-architecture.md). |
| 13 | `INAPPLICABLE` | `COMPLETED` / `INAPPLICABLE`: an intervention matched zero or several events, so the scenario did not run as defined (FR03). |
| 14 | `CANCELLED` | The run ended `CANCELLED` because someone else cancelled it (FR09), not because of this CLI. |
| 20 | `INFRA_ERROR` | The run ended `INFRA_ERROR`: reset, health check, proxy or oracle failed. The stand failed, not the system under test (FR06). |
| 21 | `CONTROLLER_ERROR` | No verdict could be obtained: controller unreachable, network error, HTTP 5xx, an unexpected status or redirect, a malformed response, an unknown or inconsistent state/outcome, a run that is not this invocation's, or a stand still busy after `-busy-wait`. |
| 22 | `WAIT_TIMEOUT` | `-timeout` passed before the run was terminal. The CLI asked the controller to cancel it (see below). |
| 64 | `USAGE_ERROR` | Bad command line, including `-h`/`help` (so help can never look like a pass). |
| 65 | `INVALID_SCENARIO` | Scenario file unreadable or invalid (checked locally), or the controller rejected it with `422 INVALID_SCENARIO`. |
| 130 | `INTERRUPTED` | SIGINT or SIGTERM. The CLI asked the controller to cancel the run first. |

Codes 1 and 2 are never used, so `go run` (1) and an unrecovered Go panic (2) can never
pass for a verdict.

How to read the codes in CI:

- **Not every non-zero code is an invariant violation.** Only 10 is. 11 to 13 are
  non-PASS verdicts with different meanings.
- **Not every non-zero code is worth retrying.** 10 to 14 are verdicts about this
  run; re-running repeats the experiment, it does not fix a flaky check. 20 to 22 and 130
  mean there is no verdict; a retry may help once the stand or controller is healthy.
  64 and 65 are caller errors that a retry cannot fix.
- Anything the CLI cannot positively identify fails closed to 21. An unknown outcome is
  never reported as PASS.

## Output

**stdout** carries exactly one JSON object on one line, for every normal execution path,
including usage and scenario errors. **stderr** carries progress and diagnostics only.

```json
{"schema_version":1,"tool":"reprocli","result":"VIOLATION","exit_code":10,
 "controller":"http://127.0.0.1:7100","scenario_file":"config/scenario.example.json",
 "scenario_id":"double-payment-demo","version_id":"ver_…","run_id":"run_…",
 "idempotency_key":"reprocli-…","state":"COMPLETED","outcome":"ORIGINAL_FAILURE",
 "stop_reason":"payment_exactly_once violated: expected 1, actual 2",
 "deadline_exceeded":false,"cancel":null,"error":null,"elapsed_ms":3120}
```

| Field | Meaning |
|---|---|
| `result`, `exit_code` | The classification and the process exit code (always consistent). |
| `scenario_id`, `version_id`, `run_id`, `idempotency_key` | Identity of what was created; empty fields are omitted. |
| `state`, `outcome`, `stop_reason` | Last run record observed from the controller. |
| `deadline_exceeded` | `true` if `-timeout` passed, even when a verdict is reported (see below). |
| `cancel` | `null`, or what happened after the deadline or an interrupt: `reason` (`deadline`/`interrupt`), `status` (the controller's answer: `cancel_requested` or `not_running`), `error` (why the cancel request failed) and `terminal_state_observed`. |
| `error` | `null`, or `kind` (`usage`, `scenario`, `transport`, `http`, `protocol`, `identity`), `op`, `http_status`, `code`, `message`, `correlation_id`. |
| `warnings` | Present when something needs attention, e.g. a run that may still exist or occupy the stand. |

Keep the JSON in a file rather than a pipe. In a pipeline the shell reports the exit
status of the last command, unless `set -o pipefail` is on.

## Timeouts, cancellation and retries

- Every HTTP request is bounded by `-request-timeout`, and everything before a terminal
  state by `-timeout`.
- **Deadline.** When `-timeout` passes with a run in flight, the CLI sends
  `POST /api/runs/{id}/cancel` on a context detached from the expired one, bounded to
  5 s. It then polls for up to 20 s for a terminal state, at least every 250 ms even
  with a longer `-poll-interval`. Cleanup therefore adds at most about 25 s after
  `-timeout`.
  - If the run turns out to be `COMPLETED` with a valid outcome (it finished before the
    cancel took effect), that verdict is reported with `deadline_exceeded: true` and a
    warning.
  - In every other case the result is `WAIT_TIMEOUT` (22). That includes `CANCELLED`,
    `INFRA_ERROR`, nothing observed, and an inconsistent record.
- **Interrupt.** The first SIGINT/SIGTERM triggers the same cancel-and-wait cleanup,
  and the result is always `INTERRUPTED` (130). That holds even for a verdict that was
  already on its way when the signal arrived. Any verdict observed is still recorded in
  `state`/`outcome`. A second signal exits 130 immediately, without cleanup and without
  JSON.
  - A signal that arrives during the cleanup that follows an exceeded deadline does not
    change the result. The deadline was reached first. A second signal still exits at
    once.
- **The CLI never claims the stand was released.** `terminal_state_observed: true`
  means the controller reported a terminal run state, after which it releases the
  stand. If no terminal state was observed, a warning says the run may still occupy the
  stand. Check `GET /api/runs/{run_id}` before the next run.
- **Busy stand.** `409 STAND_BUSY` is retried every `-poll-interval` for up to
  `-busy-wait`, then exit 21.
- **Run creation.** Each invocation generates one random idempotency key. If
  `POST /api/runs` gets no complete response, or a 202/200 whose body is unusable (the
  run may or may not exist), the request is retried at most twice more **with the same
  key**. A run the controller did create is then returned as a replay instead of being
  started twice or left running unnoticed. While that run is still executing, the
  controller answers the retry with 409. The CLI then keeps waiting within
  `-busy-wait`. A replay is accepted only if
  its `run_id`, `version_id`, `scenario_id` and `idempotency_key` are this invocation's.
  If the outcome stays unknown, a warning names the key.
- **Polling.** Up to 3 consecutive transient failures are tolerated: transport errors,
  5xx, and 404. The controller reports metadata-DB read failures as
  `404 RUN_NOT_FOUND`. Any malformed body, unknown state or identity mismatch fails at
  once.
- **No redirects, no proxies.** Redirects are never followed, so a mutating request is
  never replayed elsewhere and the CLI never silently switches controllers. Environment
  HTTP proxies are ignored, because the controller is localhost-only (NFR01).

## CI example

There is no CI workflow in this repository (D5). A job that already has the stand
running could use:

```sh
set -u
go build -o "$RUNNER_TEMP/reprocli" ./cmd/reprocli
set +e
"$RUNNER_TEMP/reprocli" run -scenario config/scenario.example.json \
    -base-url http://127.0.0.1:7000 -timeout 3m > reprocli-result.json
code=$?
set -e
cat reprocli-result.json
case "$code" in
  0)          echo "PASS" ;;
  10)         echo "invariant violated (original failure)"; exit 1 ;;
  11|12|13|14) echo "non-PASS verdict ($code), not the original violation"; exit 1 ;;
  20|21|22|130) echo "no verdict: infrastructure/controller problem ($code)"; exit 2 ;;
  *)          echo "caller error ($code)"; exit 2 ;;
esac
```

Which codes fail the job is the job's decision. For example, a job checking that a
bug is still reproduced would treat 10 as success.

## Tests

```
go test -count=1 ./cmd/reprocli/...          # unit, httptest and process-level tests, no stand
go test -race -count=1 ./cmd/reprocli/...
go test -short ./cmd/reprocli/...            # skips the tests that build the binary
REPRO_CONTROLLER_URL=http://127.0.0.1:7100 go test -tags=integration -run 'TestCLI_' -v ./tests/integration/
REPRO_CLI_DISRUPTIVE=1 REPRO_CONTROLLER_URL=http://127.0.0.1:7100 go test -tags=integration -run 'TestCLI_InfraErrorExitCode' -v ./tests/integration/
```

The other integration tests in that package are fixed to `127.0.0.1:7000`. On macOS,
run them from a `docker:cli` container in the controller's network namespace (see the
DEMO-40 section of VERIFICATION.md).

- `exitcode_test.go`: the exit-code contract, plus every state × outcome pair, including
  unknown and empty values.
- `client_test.go`: redirects, request bounds, body limit, error envelopes, malformed
  bodies.
- `run_test.go`: a fake controller covering usage and scenario validation, busy
  handling, idempotent retry, identity checks, malformed/inconsistent records, polling
  tolerance, the deadline grace window and interrupts.
- `process_test.go` / `process_unix_test.go`: the compiled binary's real exit status
  for every code, SIGINT/SIGTERM handling, and second-signal exit.
- `tests/integration/cli_test.go`: live TC-FR14 against the stand.
  - `TestCLI_InfraErrorExitCode` stops the inventory service, so it runs only with
    `REPRO_CLI_DISRUPTIVE=1`.
  - Exit 12 is produced live since DEMO-63 (8 December 2026). Proxy faults cannot do it:
    orders bounds each downstream call at 3 s (payments at most 2 attempts), so the
    checkout returns long before the controller's 15 s timeout. The subtest therefore
    holds a row lock on the run's own order row (see `tests/integration/timeout_test.go`).
    orders' final write waits on that lock until the controller's real deadline
    expires, and the compiled CLI exits 12. Before DEMO-63, exit 12 was covered only by
    the fake-controller and process tests.

## Limits

- One scenario, all of its interventions, one run per invocation. No reduction, no
  `active_intervention_ids`, no export.
- If the controller process dies mid-run, the run stays non-terminal in the metadata
  DB and the CLI can only time out (22). This is a controller property, not something
  the CLI can repair.
- A deadline or a signal while `POST /api/runs` is in flight can leave a run whose ID
  the CLI never received. A warning names the idempotency key. The CLI does not post
  again to find it, because that could start a run after the user asked to stop.
- A second signal that lands exactly while the JSON line is being written can cut the
  line short. The exit code is still 130.
- Response bodies are decoded with Go's `encoding/json`. Field names match
  case-insensitively, and the last duplicate key wins. A deliberately malformed
  controller on localhost could exploit that. The real controller never sends such
  bodies.
