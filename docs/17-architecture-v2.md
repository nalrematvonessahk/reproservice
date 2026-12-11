# Architecture v2: contracts, process boundaries and gRPC control plane

Status: accepted, 10 December 2026. Supersedes the "Draft API" and component layout
sections of `docs/07-architecture.md` where they conflict. Behavioural contracts
(state machine, selector, reset/fence, reduction) are unchanged.

## 1. Why

The platform's behaviour is solid and verified (FR01–FR14, NFR01–NFR06), but its
engineering shape did not match how Go services are usually built and reviewed:

| Finding (before v2) | Why it matters |
|---|---|
| Every component was one `package main` under `src/` (`src/proxy/main.go` ~930 lines) | No visible package boundaries; logic cannot be imported or tested outside its binary |
| Contracts existed only as Go structs (`internal/schema`) and prose | Nothing machine-checkable; a breaking change is found at runtime |
| Controller ↔ proxy talked through hand-rolled JSON (`/admin/...`, `/internal/runs/{id}/events`) | Ad-hoc status codes, "incompatible proxy build?" checks at runtime |
| The proxy's event ingestion endpoint lived on the controller's public port | The host could inject journal events into a run |
| No graceful shutdown, `log.Printf` only, config read ad hoc from env | Standard operational expectations not met |
| No CI on pull requests | Nothing enforced tests, formatting or contract compatibility |

## 2. Goals, non-goals, anti-goals

Goals

- A standard Go module layout: thin `cmd/<binary>` mains, all logic in `internal/<domain>`.
- Every inter-process contract written in an IDL and code-generated:
  Protocol Buffers + gRPC for the internal control plane, OpenAPI 3.1 for the public REST API.
- Contract compatibility enforced in CI (`buf lint`, `buf breaking`, OpenAPI route parity test).
- Operational hygiene: structured logging (`log/slog`), graceful shutdown, typed and validated config.
- Behaviour preserved: every existing unit and integration test still passes, re-run on the stand.

Non-goals

- Splitting runner, oracle or reducer into separate network services (see ADR-006).
- Changing the demo system under test from HTTP to gRPC. Fault injection into gRPC traffic is
  a separate, later product feature (phase C, `docs/18-grpc-fault-injection.md`).
- mTLS, service mesh, Kubernetes. The stand is a single-host Compose network with no route out (NFR01).
- OpenTelemetry export. The selector, not a trace id, is the replay key (ADR-002); tracing would
  add dependencies and proxy overhead (NFR04) without serving a requirement.

Anti-goals (a failure even if it compiles)

- Network calls inside the reset → run → assert loop that can fail independently of the stand:
  they would create new ambiguous outcomes inside a tool whose claim is reproducibility.
- A shared database between "services", or a distributed transaction replacing the single
  transaction that truncates, seeds and opens the run fence (`runner/fence.go`).
- Half-done migration: gRPC added next to the old JSON admin API, or packages split but still
  reaching into each other's internals.

## 3. Constraints

- Binding architecture rules (`docs/07-architecture.md`, ADR-001..005):
  127.0.0.1-only publish, stable selector key, fault after the upstream call, redaction,
  state machine, idempotency, reducer budget.
- Go 1.25, standard library first. New dependencies are limited to `google.golang.org/grpc`
  and `google.golang.org/protobuf` (plus what they pull in).
- Go is not installed on the host: generation and tests run in containers.
- Existing evidence in `VERIFICATION.md` keeps its historical paths; a new entry records v2.

## 4. Approaches considered

| | A. Modular monolith + gRPC control plane (chosen) | B. Full microservices | C. A + gRPC in the system under test |
|---|---|---|---|
| Shape | controller (with runner, oracle, reducer as internal packages) + proxy as separate processes; gRPC between them; OpenAPI at the edge | api-gateway, orchestrator, reducer, oracle, runner services, all gRPC | A, plus the proxy injects faults into unary gRPC calls between demo services |
| Correctness risk | none new: same processes, same transactions | reset+fence+oracle need one DB transaction → shared DB or saga; new ambiguous outcomes on every internal hop | contained in the proxy's new protocol handler |
| Cost | ~1–2 weeks; tests re-run | 3–4× A; all evidence and DEMO-50 campaign re-done | A + new FR, new tests, new scenarios |
| Defense | "we split where there is a real process boundary" (ADR-006) | "why microservices?" has no answer: one stand, one run at a time, nothing to scale | strongest: gRPC is a product capability |

A was chosen, with C as the next phase. B was rejected: its only benefit is familiarity, and
it violates the anti-goals above.

## 5. ADR-006: process boundaries follow runtime necessity

A component becomes a separate process only if it must run somewhere else, fail
independently, or scale independently.

- **proxy**: must sit in the network path between services → separate process, gRPC control API.
- **runner + oracle**: must share the test-app database transaction semantics with the run
  fence → in-process with the controller, behind Go interfaces (`resetter`, `invariantChecker`).
- **reducer**: a pure algorithm with no state and no I/O of its own; it drives candidates
  through an `Executor` interface → in-process library.
- **controller store**: the only owner of the metadata database → in-process.

Each in-process component is an `internal/` package whose only entry is its exported API, and
the orchestrator depends on interfaces, not concrete types. Extracting any of them later is a
new adapter, not a rewrite.

## 6. ADR-007: protocol per boundary

| Boundary | Protocol | Contract source | Why |
|---|---|---|---|
| Browser UI, `reprocli`, CI → controller | REST/JSON on 127.0.0.1:7000 | `api/openapi/controller.v1.yaml` | Browser-native, human-debuggable, already consumed by UI and CLI |
| controller → proxy (activate, settle, finish, abort) | gRPC, `reproservice.control.v1.ProxyControl` on proxy:9001 | `proto/reproservice/control/v1/` | Typed messages, deadlines and status codes instead of hand-parsed JSON |
| proxy → controller (journal events) | gRPC, `reproservice.control.v1.EventIngest` on controller:7001 | same | Moves ingestion off the public port: the host can no longer write events |
| demo services ↔ proxy | HTTP (unchanged) | demo code | This is the traffic under test |

gRPC runs without TLS inside `repro-net`, which is `internal: true` and has no host port
(NFR01). Port 7001 and 9001 are never published.

### Error model

gRPC status codes carry the category, `google.rpc.ErrorInfo` carries the stable reason
(`domain: "reproservice"`), mirroring the REST envelope's `code`:

| Reason | gRPC code | Meaning |
|---|---|---|
| `STAND_BUSY` | `FAILED_PRECONDITION` | another run is active in the proxy |
| `RUN_ENDED` | `FAILED_PRECONDITION` | the run was terminated and cannot be re-activated |
| `NOT_ACTIVE_RUN` | `FAILED_PRECONDITION` | settle/finish for a run that is not active |
| `RUN_FINALIZED` | `FAILED_PRECONDITION` | event for a run whose journal is closed |
| `RUN_NOT_FOUND` | `NOT_FOUND` | event for an unknown run |
| invalid wait/timeout, bad event | `INVALID_ARGUMENT` | rejected input |

Waits are `google.protobuf.Duration`, bounded server-side (60 s), and every client call sets a
deadline of wait + 3 s margin (same bounds as v1).

### Compatibility

Package `reproservice.control.v1`. CI runs `buf lint` (STANDARD) and `buf breaking` against
`main`. A breaking change requires `v2`. The REST API keeps `schema_version=1`; a Go test pins
that every route in the controller's route table is documented in the OpenAPI file and vice versa,
and the web UI type-checks its own types against TypeScript generated from the same file
(`web/src/contract.ts`), so a drift on either side fails CI.

### Where the contracts live

Contracts are kept in this repository (`proto/`, `api/openapi/`) rather than in a separate
contracts repository. A separate repository pays off when producers and consumers live in
different repositories or teams and need a versioned, published dependency. Here one team owns
every producer and consumer in one repository, so a contract change, its server and its clients
land in one commit and cannot drift between releases. What a contracts repository would give is
kept: a single source of truth, code generated from it (`buf generate`, `npm run gen:api`; CI
fails if the committed output is stale), and compatibility checks (`buf breaking`). If an
external consumer appears, `proto/` can be published to a schema registry or moved to its own
repository without changing the Go code.

## 7. Layout

```
cmd/
  controller/  proxy/  reprocli/        thin mains: config → wiring → run
internal/
  controller/          REST API, orchestrator, workload, environment, gRPC adapters
  controller/store/    metadata store (Postgres)
  proxy/               interception, run scope, fault actions, gRPC control server
  runner/ oracle/ reducer/ cli/   (moved from src/, behaviour unchanged)
  schema/ httpx/       shared domain types and HTTP helpers
  control/             proto ↔ schema conversion and error reasons, shared by both sides
  platform/            logging (slog setup) and graceful server lifecycle
  gen/                 generated protobuf/gRPC code (committed, `buf generate`)
proto/reproservice/control/v1/   *.proto (source of truth for the control plane)
proto/demo/ledger/v1/            API of the gRPC demo system (FR15, docs/18)
api/openapi/controller.v1.yaml   source of truth for the public REST API
demo/services/{orders,payments,inventory,hotel,booking,transfer,ledger}   systems under test
tests/architecture/    package dependency rules, checked by go test (docs/07, "Package rules")
web/                   React UI (moved from src/web)
```

Demo services are separated from the platform on purpose: they are the thing being tested,
not part of the product.

## 8. Runtime view

```mermaid
flowchart LR
  subgraph host[Host 127.0.0.1]
    UI[web UI :8080]
    CLI[reprocli]
  end
  subgraph edge[repro-edge]
    C[controller\nREST :7000\ngRPC EventIngest :7001]
  end
  subgraph net[repro-net, internal]
    P[proxy\nHTTP data :9000\ngRPC ProxyControl :9001]
    O[orders] -->|HTTP| P
    P -->|HTTP| PAY[payments]
    P -->|HTTP| INV[inventory]
    MDB[(postgres-meta)]
    TDB[(postgres-testapp)]
  end
  UI -->|REST| C
  CLI -->|REST| C
  C -->|gRPC Activate/Settle/Finish/AbortActive| P
  P -->|gRPC RecordEvent| C
  C --> MDB
  C -->|reset, fence, oracle| TDB
```

Run sequence (unchanged semantics): reset (one transaction: truncate, seed, open fence) →
`Activate` → workload → `Settle` → `Finish` → seal fence → oracle → verdict.

## 9. Operational conventions

- Logging: `log/slog`, JSON to stderr, `LOG_LEVEL` (debug|info|warn|error), every record has
  `component`. Headers and bodies are never logged (NFR02).
- Shutdown: SIGINT/SIGTERM cancel the root context; HTTP servers `Shutdown` and gRPC servers
  `GracefulStop` within 10 s, then hard stop. Runs interrupted by a restart are already marked
  INFRA_ERROR at the next start (DEMO-74).
- Config: each binary has a `Config` struct loaded from the environment and validated at start;
  an invalid value stops the process with a precise message. Unit-tested.
- gRPC server interceptors: panic recovery (→ `INTERNAL`, logged) and per-call logging.

## 10. Verification

- `go vet`, `gofmt`, `go test ./...`, `go test -race` for proxy and controller.
- `buf lint`, `buf generate` produces no diff.
- Integration suite (`tests/integration`) on a freshly built stand.
- Result recorded in `VERIFICATION.md` with commands and counts.

## 11. Left to the builder

Exact package-internal file split, test helper shapes, and the CI job layout are implementation
details, as long as the boundaries and contracts above hold.
