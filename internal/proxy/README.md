# proxy

HTTP interception and scheduling; owner Tamerlan.

Implemented (Go, 14 November 2026): routing `/{target}/...` between the orders/payments/inventory demo services, matching by Selector (logical_operation+source+target+method+normalized_path+attempt), the actions `delay`, `http_error` (synthesised before upstream) and `drop_response_after_success` (the upstream call completes, the event is logged, then the connection to the caller is dropped — implemented by hijacking the connection). Redaction of Authorization/Cookie/Set-Cookie before logging. The admin API (`/admin/runs/{run_id}/activate|deactivate`) limits the interventions to the currently active run. Checked by a real run: the events `forwarded`→`dropped`(parent_event_id)→repeated `forwarded` are visible in `GET /api/runs/{id}/events`.

Update 18 November 2026 (DEMO-52): `DELETE /admin/runs/{run_id}/activate` now answers `{"status":"deactivated","fired":{"<intervention_id>":<number of selector matches>}}` — for every activated intervention it returns how many times its selector matched during the run (0 if it did not). The controller treats a number other than 1 as INAPPLICABLE (FR03). Unit tests: `internal/proxy/fired_test.go` (2); checked live with a scenario whose selector never fires (INAPPLICABLE instead of PASS). The rest of the proxy behaviour did not change.

Contract: docs/07-architecture.md. Acceptance: docs/06-requirements.md. The UX prototype is kept separately in prototype/.

Update 3 December 2026 (details: VERIFICATION.md):

- **NFR02, defect fixed.** The proxy no longer replaces `Authorization`/`Cookie` with `[redacted]` in the request that goes to the service: this used to break the services' own authorisation. Secrets do not reach the journal by construction: `schema.Event` has no header fields and the proxy does not log headers. Check — `TestProxy_SecretsForwardedIntactButNeverRecorded` (a control secret reaches upstream but is absent from the events and the proxy log).
- **FR04.** A delay now shows in the journal: the response event gets the intervention's `action_id` and `result: "faulted"`. Before, it was recorded as an ordinary `forwarded` without `action_id`.
- **Handler tests** (`handler_test.go`, the real handler between a fake upstream and a fake controller):
  - `http_error` is synthesised without calling upstream;
  - a delay is waited out and recorded;
  - `drop_response_after_success` gives two events linked by `parent_event_id`;
  - an upstream answer outside 2xx is passed through unchanged.
- **NFR04.** The proxy overhead was measured, see `tests/overhead/README.md`.
- **FR13, request order.** A request of an intervention with `depends_on` is held until its predecessors have executed in this run, but no longer than `DEPENDENCY_HOLD_MS` (2000 ms by default). If it did not wait long enough, it goes on without a fault, the event is `result: "held"`, and `DELETE .../activate` returns `blocked`; the controller sets INAPPLICABLE. Tests: `dag_test.go`. Details: VERIFICATION.md.

Update 7 December 2026 (DEMO-74, FR02/FR09/FR13: lifecycle of a run's request; results: VERIFICATION.md):

- **Run scope.** Every activated run gets its own scope (a context, a counter of requests in flight, an admission flag). A run's request is served in the scope's context, not the caller's: the caller giving up (orders, the 3 s client timeout) does not cancel the request, the end of the run does. The request body is buffered (up to 1 MiB) before the delay, so a client disconnect does not affect further processing.
- **The delay (FR04) and the FR13 hold** wait for the timer *or* the end of the run. The end of the run during the wait → answer 503 `RUN_ENDED`, the request is **not** sent upstream, the proxy log gets a line `… not forwarded`. Before, `time.Sleep` and the FR13 hold forwarded the request after the end anyway — this was the DEMO-64 defect. An upstream call already started when the run ends is completed (bounded by `UPSTREAM_TIMEOUT_MS`, 10000 ms by default): cutting it off would not cancel the processing in the service, it would only make the outcome unknown. A call interrupted by this timeout counts as *ambiguous*.
- **A change of the FR04 semantics (deliberate).** A delayed request that the caller has already given up on now reaches upstream after the delay (as in a real network) if the run is still going. Example: a delay of `payments /charge` longer than 3 s → orders retries, the original attempt charges too → a double payment, ORIGINAL_FAILURE. Before DEMO-74 the same scenario gave PASS or OTHER_FAILURE. The shipped and debug scenarios use 20–50 ms delays and are not affected; results of old scenario versions with a delay longer than the caller's timeout are not comparable with the new ones.
- **New admin API.**
  - `POST /admin/runs/{run_id}/settle?timeout_ms=N` — stop admitting the run's requests and wait (no longer than N ms and no longer than the caller waits) until none of its requests is in flight. Answer: `settled, pending, late_rejected, ambiguous`. A run's request that arrives after admission has stopped gets 503 `RUN_NOT_ADMITTING` and counts in `late_rejected`.
  - `DELETE /admin/runs/{run_id}/activate?wait_ms=N` — finish the run: cancel its scope, remember the ID in a bounded (256) list of finished runs, wait for the handlers. Besides `fired` and `blocked` the answer now has `settled, pending, late_rejected, aborted, ambiguous`. Requests of a finished run get 503 `RUN_ENDED`; traffic without a run and of unknown runs passes as before.
  - `POST /admin/abort-active?wait_ms=N` — recovery: finish any active run and wait for all handlers; answer `aborted_run, pending`.
  - Re-activating the active run keeps its scope and its accounting of requests in flight. Activating another run while one is active — 409, a finished one — refused.
- **Server timeouts.** `ReadHeaderTimeout` 10 s and `ReadTimeout` 30 s, so that a client that has not finished writing the body cannot hold the counter of requests in flight forever. There is no write timeout: a delay legitimately holds the answer for `delay_ms`.
- **FR13.** "Finishing a run releases held requests at once" is no longer true: a held request gets 503 when the run ends and does not go upstream. `TestProxy_FinishReleasesHeldRequest` (dag_test.go) was changed accordingly; the old expectation of 200 pinned the defect. Release without a fault after `DEPENDENCY_HOLD_MS` (`blocked`, `held`) did not change.
- **Tests.** `lifecycle_test.go` (16): the end of the run during a delay, a hold and forwarding; the caller's timeout does not cancel the request and settle waits for it; late requests and requests of a finished run; a finish that exceeds the wait; a hung upstream; the timeout of ordinary forwarding and `drop_response_after_success` — ambiguous; `abort-active`; a race of 20 rounds of concurrent requests and finish; the bounded list of finished runs; re-activation; settle stops when the caller goes away; the admin API JSON contract.

## Route profile (DEMO-78)

- The services the proxy stands in front of come from the stand's configuration only. `ROUTES_FILE` points to a JSON route profile, `{"routes":[{"target":"payments","upstream":"http://payments:8082"}, ...]}` (`config/routes.example.json` is the demo stand's routing); `ROUTES` keeps the compact form `target=url,...` used by `deploy/docker-compose.yml`. Exactly one must be set. The built-in `payments`/`inventory` default is gone: without routes the proxy exits with `no routes configured`.
- Validation (both forms): at least one route; targets match `^[a-z0-9][a-z0-9_-]{0,62}$` (one path segment, the selector's `target`); `admin` and `healthz` are reserved; no duplicates; upstreams are absolute http(s) URLs without query, fragment or credentials. An upstream may have a base path (`http://svc:8080/api`); a trailing slash is trimmed.
- **Defect fixed.** On the plain forwarding path (no fault applied) an upstream base path was joined twice (`/api/v2/api/v2/comment`): `httputil.NewSingleHostReverseProxy` already prepends it. The fault path (`drop_response_after_success`) was correct. The demo routes have no base path, so the demo stand never hit it. Regression: `TestProxy_SecondRouteProfile`, which failed before the fix.
- Tests: `routes_test.go` (no default, the demo stand's `ROUTES` unchanged, file profile, both forms refused together, missing file, rejected entries, the shipped example, a second route profile with another target and a base-path upstream through the real handler on both paths plus an unknown target).

## Package layout and gRPC control plane (10 December 2026)

Design: [docs/17-architecture-v2.md](../../docs/17-architecture-v2.md) (ADR-006, ADR-007).

- The proxy is now `internal/proxy` (a library) plus `cmd/proxy` (the binary). The former 930-line
  `main.go` is split by responsibility: `scope.go` (run scope and lifecycle, unchanged logic),
  `handler.go` (data plane), `control.go` (control plane), `sink.go` (journal events), `proxy.go`
  (`Config`, `LoadConfig`, `Run`), `routes.go`.
- **The JSON admin API is gone.** `POST/DELETE /admin/runs/{id}/activate`, `POST .../settle` and
  `POST /admin/abort-active` are replaced by `reproservice.control.v1.ProxyControlService`
  (`Activate`, `Settle`, `Finish`, `AbortActive`, and `DescribeRoutes`, which lists the targets and their protocols for the controller's import-time check) on `CONTROL_ADDR` (default `:9001`). Semantics,
  bounds (waits ≤ 60 s) and counts are unchanged; refusals carry a `google.rpc.ErrorInfo` reason:
  `STAND_BUSY`, `RUN_ENDED`, `NOT_ACTIVE_RUN` (FAILED_PRECONDITION), `INVALID_WAIT`,
  `INVALID_RUN_ID`, `INVALID_INTERVENTION` (INVALID_ARGUMENT). Interventions received over the
  wire are validated again (`control.InterventionsFromPB`).
- **Events** go to the controller's `EventIngestService` (`CONTROLLER_EVENTS_ADDR`, e.g.
  `controller:7001`) instead of `POST /internal/runs/{id}/events`. Delivery stays synchronous
  (a request is released only after its events were handed over) and bounded (2 s). Without
  `CONTROLLER_EVENTS_ADDR` events are discarded, which the proxy logs at start.
- **Operations:** structured JSON logs (`log/slog`, `LOG_LEVEL`), graceful shutdown on
  SIGINT/SIGTERM (10 s), recovery and logging interceptors on the gRPC server.
- **Tests:** the handler harness sends events through the real gRPC sink to an in-memory fake
  controller; `control_test.go` covers the full cycle, every error reason and caller
  cancellation over gRPC (replacing the two HTTP admin tests). `go test -race` passes.

## gRPC routes (FR15, 11 December 2026)

Design: [docs/18-grpc-fault-injection.md](../../docs/18-grpc-fault-injection.md) (ADR-008).

- `GRPC_ROUTES="target@listen=host:port,..."` (e.g. `ledger@:9100=ledger:9200`) gives each gRPC
  target its own h2c listener (`grpc.go`). A stand may have only gRPC routes.
- The run logic is shared with HTTP (`handler.go`, `serve`). The gRPC-specific parts are: the
  `grpc_error` action (trailers-only answer, never forwarded), `drop_response_after_success` as a
  stream reset after `grpc-status: 0`, proxy refusals answered as gRPC `UNAVAILABLE`/`INTERNAL`,
  and `grpc_status` on every journal event of a gRPC route.
- `Activate` refuses `grpc_error` on an HTTP target and `http_error` on a gRPC target
  (`INVALID_INTERVENTION`).
- Unary calls only; request and response are buffered (1 MiB cap each).
