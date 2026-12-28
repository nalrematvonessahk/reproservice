# web

React UI; owner Askhat.

Implemented (React 18 + TypeScript + Vite 4, 14 November 2026): `web` — scenario configuration (built-in examples from `config/scenario.example.json` and `config/scenarios/multi-fault-demo.json`), starting a run and tracking its state (polling), an event timeline with parent_event_id (forwarded→dropped→repeated forwarded), reduction (ddmin/sequential/dependency_aware) with the real `accepted_intervention_ids`/`runs_used`/`stop_reason`, comparison of versions, JSON export. It talks directly to the controller at `http://127.0.0.1:7000`, without a mock or a server of its own — CORS for localhost is configured on the controller side.

The visual design is the dark developer-tool design described in `web/DESIGN.md` (source: `design/reproservice.pen`).

The default controller address is `http://127.0.0.1:7000`. **On macOS port 7000 is taken by AirPlay Receiver** (answer `Server: AirTunes`, 403): turn it off in the system settings, or publish the controller port differently and set the address: `VITE_API_BASE=http://127.0.0.1:7100 npm run dev`.

Run: `cd web && npm install && npm run dev` (Node 18+ is needed: the tests use the global `Response` and `AbortController`). Build: `npm run build`.

Checked by a real run against the live stand: the main path (scenario → run → ORIGINAL_FAILURE → timeline → reduce → export) and the unhappy paths (invalid scenario → a visible error with correlation_id; STAND_BUSY 409). The check found and fixed a real contract error: `POST /api/runs` did not distinguish a missing `active_intervention_ids` field (= all interventions) from an explicit empty list `[]` (= zero active interventions, needed for the baseline/fixed version in FR11) — fixed in `internal/controller/api.go`, covered by `tests/integration/integration_test.go:TestZeroActiveInterventions_RunsCleanBaseline`.

Not checked at that time: the 390 px mobile layout and a real UX pilot with participants (docs/08-ux.md). The 390 px layout was checked later (docs/reviews/DEMO-51, DEMO-53); the UX pilot (NFR05) was recorded later, on 24 December 2026 (VERIFICATION.md).

The DEMO-51 cross-review (21 November 2026, `docs/reviews/DEMO-51-web-ui-review.md`) added: timeline filters and the intervention in the event details (FR10); a comparison with digest/seed, replays and no "fixed" conclusion before 3 runs (FR11); an export with the scenario configuration and the reduction result for any terminal state (FR12); cancelling a reduction; protection against `null` in the answers, duplicate events and a repeated idempotency key.

Tests: `npm test` (client unit tests and the end-to-end `<App/>` scenario in jsdom against a fake controller; Node ≥ 18 needed), `npm run typecheck`. Contract test against the live stand: `VITE_LIVE=1 VITE_API_BASE=http://127.0.0.1:7000 npm test -- api.live` (runs real runs and a reduction, ~1 min).

Contract: docs/07-architecture.md. Acceptance: docs/06-requirements.md. The UX prototype is kept separately in prototype/.

Running in Docker (since 7 December 2026): the `web` service in `deploy/docker-compose.yml` builds the UI (`deploy/Dockerfile.web`, Node 20) and serves it through nginx at http://localhost:8080 (127.0.0.1 only). The controller address is set at build time through `REPRO_API_BASE` (default `http://127.0.0.1:7000`). After changes in `web`, rebuild: `docker compose -f deploy/docker-compose.yml up -d --build web`.
