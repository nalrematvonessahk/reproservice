# ReproService

**Development of a Reproducible Testing Platform for Microservices with Interaction Management and Failure Scenario Reduction.**

KZ: Өзара әрекеттесуді басқару және ақау сценарийлерін қысқарту арқылы микросервистерді қайталанатын тестілеу платформасын әзірлеу.

SE-2416 · Software Engineering · Astana IT University

Tamerlan Khassenov · Aldiyar Gaisa · Askhat Rakhmetollayev

Supervisor: Arailym Orazova, Senior-Lecturer.

## Start here

- [docs/QUICKSTART.md](docs/QUICKSTART.md): run the stand and watch a double charge being reproduced and reduced.
- [START_HERE.html](START_HERE.html): an overview of the project materials that opens without installing anything.
- [VERIFICATION.md](VERIFICATION.md): what was checked, how, and with which limitations.
- Report (status as of 29 December 2026): [Word](docs/ReproService_Report_EN.docx) · [PDF](docs/ReproService_Report_EN.pdf) · [Markdown](docs/ReproService_Report_EN.md). The Markdown is the source; `scripts/build_report.py` builds the DOCX and `scripts/export_report.ps1` updates its contents and exports the PDF with Word.

## Summary

Problem: a partial failure of an inter-service call can leave an operation done but its response lost,
and a retry of that request can then break a business invariant. Users: backend and QA engineers.
Result: a local platform that saves, replays and reduces supported failure scenarios and exports the
evidence. Scope: an isolated HTTP/JSON and unary gRPC stand; no production traffic, no Kubernetes, no
full OS-level determinism.

Technologies: Go for the proxy and the controller, React + TypeScript for the UI, PostgreSQL for the
metadata and for a separate test-app database, Docker Compose for the stand. The alternatives and the
reasons: [docs/05-technology-comparison.md](docs/05-technology-comparison.md).

## Implementation status

The backend (controller, proxy, runner, oracle, reducer, the orders/payments/inventory demo services)
and the web UI (React + TypeScript + Vite) are implemented and checked by real runs on the Docker
Compose stand: the scenario that loses a successful payment response reproduces a double charge, and
`POST /api/runs/{id}/reduce` reduces the set of faults to a minimal one on the real stand (not on
synthetic data), which is visible in the UI and not only through curl. Details and limitations:
VERIFICATION.md and the READMEs of `internal/controller`, `internal/proxy`, `internal/runner`,
`internal/reducer` and `web`.

Milestones:

- 18 November 2026 (DEMO-52): runner, oracle, reducer and cancellation checked and fixed (FR02, FR06,
  FR08, FR09, NFR06); three defects found on the live stand and fixed, unit and integration tests added.
- 3 December 2026 (DEMO-64): the empty seed is a deliberate deterministic baseline; what is reset, what
  is not, and what the seed hash identifies: `internal/runner/README.md`. Reset is an SQL truncate, not
  a volume re-creation.
- 7 December 2026 (DEMO-74): isolation between runs. A run fence in the test-app database; the proxy
  does not forward delayed or held requests of a finished run; the controller waits for a run's
  requests before the oracle and restores the stand after a failure or a restart.
- 8 December 2026 (DEMO-63): TIMEOUT checked live on the stand, not only by unit tests.
- 9 December 2026 (DEMO-50, DEMO-43): the comparison campaign
  (`tests/experiment/evidence/compare-s1-s6/`, with `tests/results.csv` as its projection) and NFR03
  (30/30 on S1, `tests/experiment/evidence/nfr03-s1/`). ddmin and dependency_aware do not differ on the
  six scenarios (details: VERIFICATION.md).
- 10 December 2026: architecture v2 (see below).
- 11 December 2026: gRPC fault injection (FR15, see below).
- 24 December 2026 (DEMO-45): UX pilot results recorded, NFR05 target met (4 of 5 without hints); details and
  limitations: VERIFICATION.md.
- 28 December 2026 (DEMO-72): interview records INT-01, INT-03 and INT-04 added; four records in total, INT-02
  partial ([docs/02-user-research.md](docs/02-user-research.md)).

Review: the code, the experiment results and the campaign decisions were reviewed by Aldiyar Gaisa and
Askhat Rakhmetollayev (11 December 2026). The supervisor's review is still pending
([docs/10-supervisor-review.md](docs/10-supervisor-review.md)).

Quickstart (9 December 2026, DEMO-80): `scripts/quickstart.sh` starts the stand and shows the double
charge being reproduced and reduced; connecting your own Compose system:
[docs/QUICKSTART.md](docs/QUICKSTART.md).

Starting the stand by hand:

```
docker compose -f deploy/docker-compose.yml up -d --build
curl -s -X POST http://127.0.0.1:7000/api/scenarios -H "Content-Type: application/json" -d @config/scenario.example.json
curl -s -X POST http://127.0.0.1:7000/api/runs -H "Content-Type: application/json" -d '{"version_id":"<from the answer above>","idempotency_key":"demo-1"}'
curl -s http://127.0.0.1:7000/api/runs/<run_id>
```

The web UI starts with the stand (service `web`, nginx serving the built `web`):
http://localhost:8080. Node is not needed on the machine for this; `npm run dev` in `web` is for UI
development. The controller address is built into the bundle: for another controller port set
`REPRO_API_BASE` (`deploy/compose.local-port.yml` does it for you); the UI port is set with
`REPRO_WEB_PORT`. The UI image is not part of the FR07 stand environment, so a UI change does not
block saved scenarios.

`scripts/stand-up.sh`, used instead of `docker compose ... up`, also passes the stand's image IDs to
the controller, so FR07 compares the digests too. Since 3 December 2026 the test network `repro-net` is
declared `internal` (NFR01). If the stand was started before that change, run
`docker compose -f deploy/docker-compose.yml down` once (without `-v`, the data is kept); otherwise the
database containers can stay in a network without a DNS name and the controller will not find them.

Tests: `go test ./...` (unit, no stand) and `go test -tags=integration ./tests/integration/...` (needs
the running stand; without Go on the host, cross-compile the test binary in a container, see
tests/integration/README.md).

Running from CI (FR14, DEMO-40): the `reprocli` CLI runs one scenario through the controller API and
returns different exit codes for PASS, an invariant violation and an infrastructure error. Build the
binary (`go build -o reprocli ./cmd/reprocli`) instead of using `go run`: `go run` turns any non-zero
code into 1. The exit-code contract, the JSON result and a CI example:
[internal/cli/README.md](internal/cli/README.md).

## Architecture v2 (10 December 2026)

The code follows the standard Go layout, and every process boundary has a written contract
(design and ADR-006/007: [docs/17-architecture-v2.md](docs/17-architecture-v2.md)).

| Path | What |
|---|---|
| `cmd/controller`, `cmd/proxy`, `cmd/reprocli` | Thin `main` packages: config → wiring → run |
| `internal/controller`, `internal/proxy`, `internal/runner`, `internal/oracle`, `internal/reducer`, `internal/cli` | All platform logic, one package per component |
| `internal/schema`, `internal/control`, `internal/platform` | Domain types; proto ↔ domain conversion and error reasons; logging, graceful lifecycle, gRPC conventions |
| `proto/reproservice/control/v1` | Control-plane contract (gRPC): `ProxyControlService`, `EventIngestService` |
| `api/openapi/controller.v1.yaml` | Public REST contract (OpenAPI 3.1) |
| `internal/gen`, `web/src/generated` | Code generated from the contracts (committed; CI checks it is current) |
| `demo/services/*` | The demo system under test, kept apart from the platform |
| `web/` | React UI |

Contracts are generated, not hand-written:

```
docker run --rm -v "$(pwd -W)":/workspace -w /workspace bufbuild/buf:1.76.0 lint
docker run --rm -v "$(pwd -W)":/workspace -w /workspace bufbuild/buf:1.76.0 generate
cd web && npm run gen:api
```

The controller ↔ proxy control plane runs over gRPC on ports 7001 and 9001 inside `repro-net`; neither is
published to the host (NFR01). The proxy's journal events no longer go through the public REST port.
Evidence: VERIFICATION.md, "Update: 10 December 2026 — architecture v2".
CI (`.github/workflows/ci.yml`) runs gofmt, vet, unit and race tests, `buf lint`/`breaking`, OpenAPI
lint and the web checks on every pull request.

## gRPC fault injection (11 December 2026)

The proxy also faults unary gRPC calls between services (FR15): one proxy port per gRPC target
(`GRPC_ROUTES`), the same selector with the gRPC method path, a new `grpc_error` action, and
`drop_response_after_success` as a stream reset after an OK answer. A third demo system,
`transfer` → `ledger` over gRPC (`deploy/docker-compose.ledger.yml`, controller on
`127.0.0.1:7400`), reproduces a double debit and reduces it to the lost Debit response. Design:
[docs/18-grpc-fault-injection.md](docs/18-grpc-fault-injection.md); stand: [deploy/ledger/README.md](deploy/ledger/README.md).
Evidence: VERIFICATION.md, "Update: 11 December 2026 — FR15".

## Documents

- [01-proposal.md](docs/01-proposal.md)
- [02-user-research.md](docs/02-user-research.md)
- [03-literature-review.md](docs/03-literature-review.md)
- [04-system-comparison.md](docs/04-system-comparison.md)
- [05-technology-comparison.md](docs/05-technology-comparison.md)
- [06-requirements.md](docs/06-requirements.md)
- [07-architecture.md](docs/07-architecture.md)
- [08-ux.md](docs/08-ux.md)
- [09-team-plan.md](docs/09-team-plan.md)
- [10-supervisor-review.md](docs/10-supervisor-review.md)
- [11-readiness.md](docs/11-readiness.md)
- [12-references.md](docs/12-references.md)
- [13-git-youtrack.md](docs/13-git-youtrack.md)
- [14-source-audit.md](docs/14-source-audit.md) · [15-reducer-decision.md](docs/15-reducer-decision.md) · [16-topic-check.md](docs/16-topic-check.md)
- [17-architecture-v2.md](docs/17-architecture-v2.md) · [18-grpc-fault-injection.md](docs/18-grpc-fault-injection.md)

## Links

- Repository: https://github.com/nalrematvonessahk/reproservice
- YouTrack: https://nalrematvonesah.youtrack.cloud (project DEMO)
- Supervisor feedback: pending.

## Package check

Python 3: `python scripts/validate_package.py`. It checks the structure and format of the files and the
consistency of the experiment evidence; it does not run the platform. Sources:
docs/references.json and docs/12-references.md.

The first pre-defense (24 October 2026) used the materials of 14 October, including a Russian edition
of the report; they are kept under the git tag `pre-defense-1`.
