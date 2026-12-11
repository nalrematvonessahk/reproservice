# 18. Fault injection into gRPC calls (FR15)

Status: implemented on branch `grpc-faults` (11 December 2026), on top of architecture v2
(`docs/17-architecture-v2.md`). Reviewed by the team on 11 December 2026; the supervisor has not reviewed it yet.

## Why

Until now the proxy could only fault HTTP/1.1 JSON calls between services. Many microservice
systems talk gRPC to each other. The question the platform answers is the same for both
protocols: does the system survive a lost response after the callee has done its work
(ADR-001)? FR15 adds unary gRPC calls without changing that model, the selector or the run
lifecycle.

## Goals and non-goals

Goals

- The same intervention model for gRPC: one stable selector, the fault after the upstream call
  where the action needs it, an append-only journal, `INAPPLICABLE` on ambiguity.
- No change to the system under test beyond the address it dials. HTTP services point at
  `http://proxy:9000/<target>`; gRPC clients dial the proxy's port for the target.
- A demo that shows the difference between a fault before the call and a lost response after it,
  over gRPC.

Non-goals

- Streaming RPCs. Only unary calls are supported: the proxy buffers the whole request before
  forwarding it, so a streaming call cannot work through a gRPC route.
- TLS between the services. The stand network is internal and has no route out (NFR01); gRPC
  runs as h2c (HTTP/2 without TLS).
- Decoding protobuf messages. The proxy never parses payloads, so it needs no `.proto` files of
  the system under test, and secrets in messages never reach the journal (NFR02).

## ADR-008: one proxy listener per gRPC target

Context. An HTTP client can put the target in the path (`/payments/charge`). A gRPC client
cannot: the path is always `/package.Service/Method`.

Options considered:

| Option | Against it |
|---|---|
| Route by `:authority` | Every client must override the authority (`grpc.WithAuthority`), which is a code change in the system under test. |
| Route by method path (package to target) | Breaks when two services implement the same service, and needs a mapping per method. |
| **One listener per target** | One port per gRPC target on the proxy. |

Decision. Each gRPC route gets its own proxy listener:
`GRPC_ROUTES="ledger@:9100=ledger:9200"` (`target@listen=host:port`). Everything that arrives on
`:9100` belongs to target `ledger`. The client is configured with `proxy:9100` instead of
`ledger:9200`. This is the same kind of change as for HTTP services.

Consequences. The proxy opens one extra port per gRPC target. These ports are inside the
Compose network and are not published (NFR01). A stand may have only gRPC routes. The listen
addresses must not collide with the data or control ports; the proxy refuses to start
otherwise.

## Design

Selector. Method `POST` (every gRPC call is an HTTP/2 POST) and `normalized_path` =
`/package.Service/Method`. The selector headers become gRPC metadata with the same names in
lower case (`x-logical-operation`, `x-source`, `x-run-id`, `x-attempt`). HTTP/2 headers are
lower case anyway, so the proxy reads them with the same code.

Actions:

| Action | HTTP route | gRPC route |
|---|---|---|
| `delay` | Hold, then forward (FR04) | Same |
| `http_error` | Synthesized HTTP status before upstream (FR04) | Refused |
| `grpc_error` (new, `grpc_code` 1..16) | Refused | Synthesized gRPC status before upstream: a trailers-only response with `grpc-status` |
| `drop_response_after_success` | Upstream completes, the TCP connection is closed (FR05) | Upstream completes with `grpc-status: 0`, then the caller's HTTP/2 stream is reset (`RST_STREAM`) |

Resetting the stream is the HTTP/2 equivalent of closing the connection. Only that call fails,
and other calls on the same connection are unaffected. The client sees a transport error
(`INTERNAL` or `UNAVAILABLE` in grpc-go) and cannot tell whether the debit happened. A call that
returned a non-OK status is relayed unchanged, as an HTTP error is for FR05.

Buffering. To decide after the upstream call, the proxy buffers the request and the response,
both capped at 1 MiB (the same cap as for HTTP run requests), and relays the trailers itself.

Refusing mismatched actions. One rule, `schema.Intervention.CheckProtocol`, is applied twice:

- **At import (since 11 December 2026).** The controller asks the proxy for its targets and
  their protocols (`ProxyControlService.DescribeRoutes`) and refuses a mismatch with 422
  `PROTOCOL_MISMATCH`, naming the intervention in `field`. Nothing is stored. If the proxy
  cannot be asked within 2 s, the scenario is stored and the answer says
  `protocol_check: "skipped_proxy_unavailable"`. A target the proxy does not carry is left to
  the run, where its selector never matches (INAPPLICABLE).
- **When a run starts.** The proxy checks again in `Activate` (`INVALID_INTERVENTION`). The run
  ends as `INFRA_ERROR` with the reason, and no request of that run reaches the system under
  test.

Journal. `schema.Event` gains `grpc_status` (proto `optional int32 grpc_status = 16`, OpenAPI
`grpc_status`, column `events.grpc_status`). It is set on gRPC routes, including `0` for OK, and
absent on HTTP routes. The UI shows it as `gRPC OK`, `gRPC UNAVAILABLE` and so on.

Compatibility. All contract changes are additive: a new enum value, new fields and a nullable
column. The controller adds the column to an existing metadata volume at start
(`EnsureSchema`).

## Demo: ledger over gRPC

`deploy/docker-compose.ledger.yml` (controller on `127.0.0.1:7400`), profile `ledger-demo`:

- `transfer` (HTTP `POST /transfer`) reads the balance with `LedgerService/GetBalance`, then calls
  `LedgerService/Debit`. Both calls go through the proxy's gRPC route. Each call is retried once
  on `UNAVAILABLE`, `INTERNAL`, `UNKNOWN` or `DEADLINE_EXCEEDED`.
- `ledger` (gRPC `:9200`, health on HTTP `:8093`) does not deduplicate debits.
- Invariant `debit_exactly_once`.

Scenarios:

- `config/ledger/double-debit.json`: `drop-debit` drops the first Debit response, and
  `unavailable-balance-decoy` fails the first GetBalance before it reaches ledger. The run is
  `ORIGINAL_FAILURE` (2 debits), and every reducer keeps only `drop-debit`.
- `config/ledger/error-before-debit.json`: `grpc_error` UNAVAILABLE on the first Debit. The retry
  debits once, so the run is `PASS`. The same call faulted before the work is harmless, and
  faulted after the work it is the bug. This is the thesis of the platform (ADR-001), now on
  gRPC.

## Verification

- Unit tests in `internal/proxy/grpc_test.go` use a real gRPC upstream and a grpc-go client
  through the proxy's h2c listener. They cover forwarding, `grpc_error` never reaching upstream,
  the drop after success, no drop after an upstream error, delay, gRPC status on refusal,
  rejecting HTTP/1, route parsing and the `Activate` protocol check. The drop and error tests
  were confirmed to fail when their behaviour is removed.
- Unit tests for the conversion (`internal/control`), the schema, the store (Postgres), the web
  status names and the demo's retry policy.
- Stand tests in `tests/integration/ledger_test.go` (`REPRO_LEDGER_CONTROLLER_URL`).

Evidence: `VERIFICATION.md`, "Update: 11 December 2026 — FR15".

## Limitations

1. Unary calls only. There is no per-message fault for streams.
2. A protocol mismatch is found at import only while the proxy is reachable; otherwise only
   when the run starts.
3. No TLS on gRPC routes.
4. The demo client's retry policy is hand-written (like the HTTP demos), not gRPC's built-in
   retry service config.
5. The overhead of the gRPC path (NFR04) has not been measured.
