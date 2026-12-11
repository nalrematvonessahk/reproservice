# DEMO-53: acceptance of the web UI (FR10, FR11, FR12, NFR05)

Accepted by: Askhat (owner of `src/web`). Date: 22 November 2026. The state checked is `main` after merging DEMO-51 (Aldiyar's cross-review, `docs/reviews/DEMO-51-web-ui-review.md`) plus the branches `task-demo-57` and `task-demo-56`. The backend code did not change.

## What was checked and how

| Check | Result |
|---|---|
| Reading `src/web/src` (`App.tsx`, `components/*`, `api.ts`, `hooks.ts`, `compare.ts`, `exportDoc.ts`, `events.ts`) against the FR10, FR11, FR12 criteria of `docs/06-requirements.md` | done |
| `npm run typecheck` | no errors |
| `npm test`: end-to-end tests of `<App/>` with a fake controller, client and component tests, axe-core checks | 118 passed, 4 skipped (`api.live.test.ts` runs only on the live stand) |
| Real Chrome at 390 and 1280 px, API mocked, the empty state and a finished run with a reduction and an export: horizontal scrolling and axe-core | no scrolling; before the fixes axe found 4 violations, after the fixes (`task-demo-57`) none |
| `npm test` with the live controller: `VITE_LIVE=1 npm test -- api.live` (stand started directly) | 4 of 4 |
| `go test -tags=integration ./tests/integration/...`: on the stand started directly and on the `docker compose` stand (tests in a `golang:1.25` container) | passed on both (`ok reproservice/tests/integration 27.427s` on the compose stand) |
| Stand `docker compose -f deploy/docker-compose.yml up -d --build` (Docker Desktop, Windows): 7 containers, both PostgreSQL healthy; the UI in real Chrome (built-in browser) through the Vite dev server proxy, because the browser does not allow requests from `localhost:5173` to port 7000 | done, see the section "Run on the docker compose stand" |
| Stand started directly (the same binaries from `main` and two PostgreSQL 16, without Docker): the UI in Chrome at 390 and 1280 px | done, see the section "Run on the live stand" |
| UX pilot with participants (NFR05) | **not done** |

## Compliance with the requirements

| Requirement | Criterion | Verdict | Basis |
|---|---|---|---|
| FR10 | Filters by service and event type; the selected event reveals the selector and the intervention result | Accepted on the code, the tests and the stand run | `EventTimeline.tsx`: service, phase, result filters with an "n of m" counter; the details show the selector, `action_id`, the intervention from the scenario and the parent event. Tests `EventTimeline.test.tsx`, `App.flow.test.tsx` |
| FR11 | For the original and the fixed version the digest, the same seed/scenario and separate results are shown; no "fixed" conclusion without replays | Accepted on the code, the tests and the compose stand run (3/3 replays for the reduced and the empty set, cancelling a comparison), with a caveat | `compare.ts`: a conclusion only from `MIN_REPEATS_FOR_CONCLUSION = 3` runs and without the word "fixed"; `ComparePanel.tsx` shows the version, seed and digests of both sides. Caveat: if the digests are not pinned in the scenario, the UI says "none pinned" and the controller does not check them, so the digest comparison is not actually confirmed |
| FR12 | The JSON contains schema_version, the configuration, outcome and links to the events; no secret headers | Accepted on the code, the tests and the stand run | `exportDoc.ts` adds `scenario` and, if present, `reduction` to the controller's answer (`schema_version`, `run` with `outcome`, `events`); export is available for any terminal state. The file downloaded from the stand: keys `events`, `reduction`, `run`, `scenario`, `schema_version`, 4 events, `outcome = ORIGINAL_FAILURE`, no `authorization`, `cookie`, `set-cookie` strings in the file |
| NFR05 | 4 of 5 users open a scenario, find the violation and export the result within 5 minutes without hints | **Not accepted** | The pilot was not done. The protocol and an empty results table are prepared in `docs/ux-pilot/` (branch `task-demo-45`). This requirement can be closed only on the records of five real sessions |

## Run on the docker compose stand

Scenario `multi-fault-demo`, steps through the UI buttons. Load and validate, Start run: `ORIGINAL_FAILURE` (`payment_exactly_once violated: expected 1, actual 2`), 4 events in the timeline; the details of `fault/dropped` show the intervention `fault-1` and the parent event. Reduce (ddmin): `stop_reason: minimal`, `fault-1` accepted, 9 runs of 100 (6 confirmations). Comparison: reduced set, 3 replays: `ORIGINAL_FAILURE 3/3`; empty set, 3 replays: `PASS 3/3` with the caveat "not a proof", the word "fixed" does not appear; cancelling a comparison at 5 replays left 2 recorded runs without a conclusion ("2 run(s) is not enough"). Cancelling a reduction (sequential): `stop_reason: CANCELLED`, 8 runs, the set marked "1-minimal: no -- the search did not finish". Export: the file (preview) contains `events`, `reduction`, `run`, `scenario`, `schema_version`, 4 events, `outcome = ORIGINAL_FAILURE`, no `authorization`, `cookie`, `set-cookie` strings; the preview is reachable from the keyboard. Downloading the file with the Download file button was not checked here (checked on the stand started directly).

axe-core on this page (a 618 px wide window) found one more defect: the `dt` labels in the neutral block of the reduction result (visible after a cancel) are below 4.5:1. Fixed in `task-demo-56`, a test of the label contrast was added.

## Run on the live stand without Docker

Scenario `multi-fault-demo` in real Chrome against the live controller, steps through the UI buttons: load and validate the scenario, Start run, `ORIGINAL_FAILURE` in about 2 s, 4 events in the timeline without duplicates, the `fault/dropped` event reveals the parent event, Reduce (ddmin): `stop_reason: minimal`, 9 runs of 100 (6 confirmations), Export JSON and Download file. The whole scenario took about 4 s: this is how the UI works, not an NFR05 pilot result, because the person doing the check went through it. At 390 and 1280 px there is no horizontal scrolling, axe-core finds no violations, no HTTP errors. Not run: the comparison of versions with replays (FR11) and cancelling a reduction; Aldiyar checked those.

This run found one more defect that the mocked data did not show: grey secondary text on the selected timeline row is below 4.5:1 (axe, `color-contrast`). Fixed in `task-demo-56`, contrast ratio tests were added.

## Found during acceptance and fixed

The fixes are in `task-demo-57`, the checks in `task-demo-56`.

| No. | Where | Issue | Fix |
|---|---|---|---|
| 1 | `styles.css` | Contrast of the event time in the timeline 4.17:1 where 4.5:1 is required | colour `#52627a` |
| 2 | `ExportPanel.tsx`, `RunPanel.tsx` | Scrollable `<pre>` blocks are not reachable from the keyboard | `tabIndex=0`, a role and a region name |
| 3 | `App.tsx` | No level-one heading; the controller address block is outside the page landmarks | `h1`, a named `aside` |
| 4 | `index.html` | `lang="ru"` with an English UI | `lang="en"` |
| 5 | `styles.css` | Buttons and fields below 44 px on narrow screens and touch devices; `prefers-reduced-motion` not respected | minimum height 44 px, animation turned off |
| 6 | `styles.css` | Secondary `.muted` text on the selected timeline row: contrast below 4.5:1, found on the live stand | colour `#52627a`, contrast ratio tests (`task-demo-56`) |
| 7 | `styles.css` | `.kv dt` labels in the neutral block of the reduction result: contrast below 4.5:1, found on the compose stand | colour `#52627a`, a test over all banner backgrounds and the details panel (`task-demo-56`) |

## What remains

1. NFR05: run the pilot according to `docs/ux-pilot/PROTOCOL.md` on the finished UI, record the results, then update `docs/08-ux.md` and `docs/11-readiness.md`.
2. `VITE_LIVE=1 npm test -- api.live` was run only against the stand started directly, not against the `docker compose` stand.
3. FR11: pin `image_digests` in the scenario for the demonstration, otherwise the comparison shows "none pinned".
4. The 390 px width was checked only in desktop Chrome on the stand without Docker; on the compose stand the UI was viewed in a 618 px wide window. Real mobile devices were not checked.

## Decision

FR10, FR11 and FR12: accepted, provided `task-demo-56` (the contrast fix and the tests) is merged. NFR05: not accepted until the pilot.

## Re-check after the redesign (8 December 2026)

Everything above refers to the UI before the redesign. Here the merge of `main` with the branches `task-demo-71` and `task-demo-70` (the DEMO-68, DEMO-69 redesign, the DEMO-68 and DEMO-70 fixes) was checked on the `docker compose` stand. The run is automated, in headless Edge; it does not replace a personal look by the person accepting.

| Check | Result |
|---|---|
| `npm test` and `npm run build` | 188 passed, 4 skipped; the build has no errors |
| `VITE_LIVE=1 npm test -- api.live` against the compose stand (on the state before the DEMO-70 style fix) | 4 of 4 |
| Invalid JSON; a scenario with an unknown intervention type | `INVALID_JSON`; `INVALID_SCENARIO` with `correlation_id` |
| A run while the stand is busy | `STAND_BUSY` with `correlation_id` |
| FR10: filters and event details | the result and service filters give 1 of 4; the details show the selector, `action_id`, the intervention, the parent event, the cause chain with the retry |
| Reduce (ddmin) | 1 of 2 kept, 9 runs, `stop_reason: minimal` |
| FR11: reduced and empty set, 3 replays each | `ORIGINAL_FAILURE 3/3` and `PASS 3/3` with the caveat; the word "fixed" does not appear |
| FR12: export preview | keys `events`, `reduction`, `run`, `scenario`, `schema_version`; 4 events; `ORIGINAL_FAILURE`; no `authorization` and `cookie` strings. The file download was not checked |
| 1440 and 390 px, light and dark theme | no horizontal scrolling and no console errors, keyboard focus is visible; the infra error state was captured only at 390 px in the light theme, the running state was not captured |

Found in the review and fixed in `task-demo-68`: the time on the lanes was counted from the proxy start; the cause chain did not show the retry; a held request (FR13) looked like an applied intervention; "Needed" was written for a set without proven 1-minimality; the `stop_reason` was not shown; a re-import error was not visible on the Reduce and Verify steps.

Remains: the scenario still does not pin `image_digests`; the proxy does not send `request` phase events, so the lanes show only responses and interventions; NFR05 is not accepted until the pilot; real mobile devices were not checked. Decision (8 December 2026): Askhat went through the new UI personally, no remarks. FR10, FR11 and FR12 are accepted. NFR05 is not accepted until the pilot (DEMO-45).
