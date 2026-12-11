# DEMO-51: cross-review of the web UI (`src/web`; FR10, FR11, FR12)

Reviewer: Aldiyar. Date: 21 November 2026. Author of the reviewed code: Askhat. Branch `task-demo-51`, the backend did not change.

## What was checked and how

| Check | Result |
|---|---|
| Reading `docs/07-architecture.md`, `docs/reviews/DEMO-54-backend-review.md`, `src/controller/api.go`, `store.go`, `orchestrator.go`, `internal/schema`, all files of `src/web` | done |
| The Docker stand (`deploy/docker-compose.yml`) started locally, the controller port published as `127.0.0.1:7100` (see remark 11) | done |
| Manual `curl` requests to every endpoint the UI uses (response shape, `null`, 404/409/422, repeated key, event cursor) | done |
| `src/web/src/api.live.test.ts` — the UI client against the live controller: scenario → run → events → export → reduce (ddmin, `minimal`) → empty intervention set (`PASS`) → errors | 4/4 passed |
| `src/web/src/App.flow.test.tsx` — the real `<App/>` in jsdom against a fake controller whose response shapes were checked against the live one | 20/20 passed |
| Unit tests `api`, `events`, `compare`, `exportDoc`, `scenario` | 42/42 passed (including `styles.test.ts`) |
| A real browser (Chrome for Testing 156 through `playwright-core`) against the live stand | 58/58 checks, see the section "Smoke test in a real browser"; no UX pilot with participants was done |

## Remarks (before the fixes) and their status

Severity: **H** — breaks the main scenario or a requirement; **M** — misleads or loses data; **L** — code quality.

| No. | Severity | Where | Issue | Status |
|---|---|---|---|---|
| 1 | H (FR10) | `EventTimeline.tsx` | No filters by service and event type, which FR10 requires. The selected event showed the `action_id` but not the intervention itself. | Fixed: service / phase / result filters with an "n of m" counter, a reset button, the intervention from the scenario by `action_id` in the details |
| 2 | H (FR11) | `ComparePanel.tsx` | No digest, seed and scenario version next to the results. The conclusion was drawn from **one** run, although FR11 says "no 'fixed' conclusion without replays". | Fixed: version, seed (+hash) and digests shown for "before" and "after"; replays 1/3/5; a conclusion only after ≥ 3 finished runs, worded as "the failure was not observed in N runs, this is not a proof" |
| 3 | H | `ComparePanel.tsx` | An outdated claim: "an empty `active_intervention_ids` is treated as missing, a zero set cannot be requested". Checked on the stand: `[]` gives a run with 0 interventions and `PASS` (fixed in the backend earlier, see `src/web/README.md`). The UI showed false warnings. | Fixed: the false texts were removed |
| 4 | H (FR12) | `ExportPanel.tsx` | FR12 requires the "configuration" in the JSON. The `GET /export` answer contains only `schema_version`, `run`, `events`: neither the scenario nor the parameters. The file could not be reproduced. Export was available only for `COMPLETED`, not for `CANCELLED`/`INFRA_ERROR`. The reduction result was not in the file. | Fixed on the UI side (the backend did not change): `scenario` and, if present, `reduction` are added to the file; export is available for any terminal state; the number of events, the outcome and a "no events" mark are shown before the download. For the gap with the backend see "Discrepancies" |
| 5 | H | `hooks.ts` | Duplicate events. The cursor is in milliseconds while `created_at` is stored in microseconds, so the last event of a page comes again (**confirmed on the stand**, this is remark 8 of DEMO-54). The UI appended the page without a check: the event was shown twice and the React `key` was duplicated. | Fixed: merge by `event_id` |
| 6 | M | `hooks.ts` | After the run finished, event polling made exactly one request. If there were more events than a page (500), the tail was lost without a sign. | Fixed: all pages are fetched until a short page or no new events |
| 7 | H | `api.ts`, `ScenarioPanel.tsx` | Page crash. (a) The controller returns `"events": null`, `accepted_intervention_ids: null` for empty lists (a Go nil slice), the client accessed `.length`. (b) The UI keeps the JSON pasted by the user; `depends_on` is optional for the backend, and `RunPanel` reads `iv.depends_on.length` → `TypeError` and a white screen. | Fixed: `null → []` normalisation in the client, `normalizeScenario`; JSON that is not an object (`null`, `[]`) is rejected before the request |
| 8 | H (FR09) | `ReductionPanel.tsx` | A reduction runs as one long HTTP request, and run Cancel is disabled for a `COMPLETED` run. Cancelling a reduction, which the backend supports (`POST /cancel` with the parent run ID), was unreachable from the UI. | Fixed: a "Cancel reduction" button |
| 9 | M | `App.tsx` | Repeating Start with the same idempotency key and another set of interventions silently showed the **old** run (on the stand: 200 with the previous `active_intervention_ids`). | Fixed: a note "the key is already used…" with the difference of the sets |
| 10 | M | `App.tsx` | The reduction result could be shown under another run/scenario if the user navigated away while the request was running. "Start a different run" and loading a scenario were available during a reduction. | Fixed: a result for another run is discarded, the buttons are disabled |
| 11 | M | environment | The default address `http://127.0.0.1:7000` on macOS is taken by **AirPlay Receiver** (`Server: AirTunes`, answer 403) — the UI "does not see" the controller. The page header showed a hard-coded address. | The header takes the real `API_BASE`; the README describes `VITE_API_BASE` and the reason |
| 12 | M | `hooks.ts` | Any error while polling the run (including a brief network one) stopped polling forever in a non-terminal state. | Fixed: up to 5 retries on status 0/5xx |
| 13 | M | `api.ts` | `res.json()` and then `res.text()` in the error handler: the body was already read, so the real text of a non-JSON error (HTML 502) was lost. A 200 with a non-JSON body gave a raw exception. | Fixed: the body is read once; codes `HTTP_<status>`, `INVALID_RESPONSE` |
| 14 | M | `explain.ts` | The RESETTING text claimed that image digests are checked. The controller does not check them (DEMO-54, remark 5). There was no explanation for the `INFRA_ERROR` stop_reason; `confirmed`, `one_minimal` and the budget were not shown, and an unconfirmed set was displayed as "accepted". | Fixed |
| 15 | L | `App.tsx`, 6 components | Six copies of "ApiError → error object", three copies of the list of terminal states. | Reduced to `describeError` and `isTerminalState` |
| 16 | L | `ExportPanel.tsx` | The download link was not added to the DOM (`click()` is unreliable in some browsers). | Fixed |

## Second pass: 10 remarks of the external review (run 2 of 3) on the fixes above

The external review returned 10 remarks (UR-1…UR-10). All were accepted as valid and fixed in commit `e32566e`. In the first version of this section UR-9 was folded into line 17 and UR-4 merged two places of the report; below the mapping is explicit. "UR severity" is the external review's own rating.

| UR | File (per the report) | UR severity | Line | Issue and fix | Test |
|---|---|---|---|---|---|
| UR-1 | `App.tsx` | normal | 17 | Reset in the header was active during a reduction: the panel with "Cancel reduction" disappeared, the reduction could not be cancelled, and loading a scenario stayed blocked until the budget ran out. Reset is disabled while something holds the stand | `App.flow`: "keeps Reset and navigation locked…" |
| UR-2 | `ComparePanel.tsx` | normal | 18 | After a run replay the reduction result was reset but `mode="reduced"` stayed: the selector showed "None" while all interventions were sent. The mode falls back to "none"; `reduced` without a set no longer turns into "all" | `App.flow`: "falls back to the 'none' set…" |
| UR-3 | `compare.ts` | nit | 19 | A uniform result of the replays (all `PASS` when the original run did not fail; all the same `OTHER_FAILURE`) was called "unstable". A `uniform` verdict was added | `compare.test` |
| UR-4 | `api.ts`, `ComparePanel.tsx` | nit | 20 | `waitForRun` (the comparison replays) did not survive a brief error, unlike the main polling. Shared `isTransientError` logic, 5 attempts; a 404 and a persistent error still abort | `api.test`: "waitForRun rides out transient failures…" |
| UR-5 | `ComparePanel.tsx` | nit | 21 | "Cancel comparison" between replays did nothing. A cancel flag stops the loop and cancels the run that has just started | `App.flow`: "stops repeating…"; browser E6 |
| UR-6 | `App.tsx` | nit | 22 | "Cancel reduction" swallowed the error and the `not_running` answer. A separate handler shows the error or `CANCEL_NOT_APPLIED` | `App.flow`: "tells the user when cancelling the reduction had no effect" |
| UR-7 | `hooks.ts` | nit | 23 | After 5 failed polls the run polling stopped forever, and the elements depending on `runActive` stayed disabled. Polling continues every 3 s and clears the error on recovery (a 404 is not retried) | `App.flow`: "recovers the run view…" |
| UR-8 | `App.tsx` | nit | 24 | The note about a repeated key ignored another scenario version with the same `id`. `version_id` is compared too | `App.flow`: "warns when a reused key belongs to another scenario version" |
| UR-9 | `App.tsx` | pre-existing | 26 | Loading a scenario and "Start a different run" were not disabled during comparison replays: `ComparePanel` was unmounted, and the run it started held the stand without an owner. The "comparison in progress" state was lifted into `App` (`onBusyChange`) and is part of the lock | `App.flow`: "stops repeating…" (Reset disabled); browser E5 |
| UR-10 | `hooks.ts` | pre-existing | 25 | A single failed request of the final event fetch was not retried and the last events were lost, although the comment promised a retry. Up to 5 retries with an increasing pause | `App.flow`: "retries the final event fetch…" (checked by mutation: with 1 retry the test fails) |

## Smoke test in a real browser (before push/PR)

Environment: Google Chrome for Testing 156 (headless, macOS), driven through `playwright-core` (installed outside the repository, in a scratch directory; it did not become a project dependency). Frontend: the `vite` dev server on `127.0.0.1:5173` with `VITE_API_BASE=http://127.0.0.1:7100`; backend: the real Docker stand (controller, proxy, orders/payments/inventory, two PostgreSQL). The script is not in the repository; the manual steps are below. jsdom and the API tests were not counted as a browser check.

Result of the last run: **58 of 58 checks**. The first run gave 50 of 54: of the four findings two were real defects (27, 28), one was an artefact of the script (arrows in a `<select>` on macOS open the native list; the check was replaced by typing a letter), and one was errors in the console provoked on purpose (422, network cut).

| Area | Checked |
|---|---|
| Main path | empty state → scenario (multi-fault) → validation → Start run → `RESETTING` → `ORIGINAL_FAILURE`; 4 events without duplicates |
| Timeline (FR10) | service / phase / result filters (the values come from the events), narrowing, an empty result with a counter, "Clear filters"; event details: selector, `action_id`, the fired intervention `drop_response_after_success`, the parent event |
| Comparison (FR11) | 1 replay — no conclusion; 3 replays `PASS 3/3` — "not a proof", no word "fixed"; 5 replays of all interventions `ORIGINAL_FAILURE 5/5`; version/seed/"digests not pinned" for both sides; cancelling the comparison (3 of 5 recorded, the last `CANCELLED`); "Reduced set" after a reduction reproduces 3/3 |
| Reduction (FR09) | ddmin: `minimal`, `fault-1`, 9 of 100 runs (6 confirmations); Reset disabled, "Cancel reduction" active during the reduction; cancelling sequential → `stop_reason: CANCELLED`; dependency_aware finishes |
| Export (FR12) | the downloaded file `reproservice-<run_id>.json`: valid JSON, equal to the preview; `events` and `run` equal `GET /api/runs/{id}/export`; no `authorization`/`cookie`; a repeated export includes `reduction`, equal to `GET /api/reductions/{id}` |
| Errors | invalid JSON, a JSON array, 422 `INVALID_SCENARIO` with `correlation_id`, a scenario without `depends_on` (before — a white screen), a network cut (`NETWORK_ERROR`), 409 `STAND_BUSY` from a second tab, a repeated key (note); no unexpected 4xx/5xx and no unhandled exceptions |
| 390 px | no horizontal scrolling (`scrollWidth = 390`), no element outside `<pre>` goes off screen, the long export JSON scrolls inside its own block; screenshots reviewed |
| Keyboard | Tab order, a visible focus ring on every element of the empty and loaded page; scenario → run entirely from the keyboard; a timeline row with Enter; `<select>` by typing a letter; file upload through `setInputFiles` |

Defects found only in the browser (jsdom does not see them), fixed and covered by regression checks:

| No. | Severity | Issue | Fix and check |
|---|---|---|---|
| 27 | M (accessibility) | `.file-label input { display: none }`: "Upload file" is unreachable from the keyboard, the focus is not visible | The field is visually hidden but stays in the Tab order; a `:focus-within` ring on the label. `styles.test.ts` (fails on the old CSS); browser J1b/J1c |
| 28 | L | Disabling Reset/navigation during a comparison came one render late (the flag was passed from an effect after painting) | `useLayoutEffect`. Browser E5 (a check right after the click: failed on the old code, passes now); jsdom cannot tell the difference |
| 29 | L | `word-break: break-all` in `.compare-env` broke ordinary words ("does no t verify") in the screenshot | `overflow-wrap: anywhere`. `styles.test.ts`; browser I4 |

Observations without code changes: Chrome requests `/favicon.ico` once (404, `index.html` has no icon) — harmless and unrelated to the task (in the first run the console showed one 404, in the second it did not repeat; most likely this one); the default checkboxes and the "Show raw run JSON" link are less than 32 px high (below the recommended 44 px for touch) — not required.

Not checked: Safari and Firefox; a real device and touch input (390 px is a window emulation); screen readers; the system save-file dialog (the download event and the file contents were checked).

### Manual check (to repeat without automation)

1. `cd deploy && docker compose up -d --build` (on macOS port 7000 is taken by AirPlay: publish the controller on another port, e.g. `127.0.0.1:7100:7000`).
2. `cd src/web && npm install && VITE_API_BASE=http://127.0.0.1:7100 npm run dev`, open `http://127.0.0.1:5173`.
3. Choose `multi-fault-demo` → "Validate & load scenario" → "Start run": wait for `ORIGINAL_FAILURE`, 4 events in the timeline.
4. Filters: service `inventory` → 1 row; phase `fault` → 1; result `dropped` + service `inventory` → "No events match…"; "Clear filters". Click `fault/dropped`: selector, intervention `drop_response_after_success`, parent event.
5. "Compare": None / 1 → no conclusion; None / 3 → `PASS 3/3`; All / 5 → `ORIGINAL_FAILURE 5/5`. During the 5 replays "Cancel comparison" → stop, Reset disabled until the end.
6. "Reduce" ddmin → `minimal`, `fault-1`; sequential and at once "Cancel reduction" → `CANCELLED`.
7. "Export JSON" → "Download file": name `reproservice-<run_id>.json`; compare `events` with `curl 127.0.0.1:7100/api/runs/<run_id>/export`.
8. Errors: paste `{not json`, `[]`, `{"schema_version":1,"id":"x"}`; stop the controller (`docker compose stop controller`) and press Start.
9. 390 px: DevTools → Device toolbar 390×844; make sure the page does not scroll horizontally.
10. Keyboard: from a clean page, Tab → a ring is visible on every element, including "Upload file"; Enter on "Validate", "Start run", a timeline row.

## Discrepancies between the documentation and the backend (not fixed, the backend did not change)

1. **Export without the configuration.** `docs/07-architecture.md` says only "GET /api/runs/{id}/export", FR12 says "the JSON contains schema_version, the configuration, outcome". The backend returns `{schema_version, run, events}`. The UI adds `scenario` and `reduction` on its side; if a self-contained export from the API is needed, that is a decision for the backend author.
2. **Silent truncation of the export at 10000 events** (`api.go`, `exportRun`). The UI warns at exactly 10000; the answer has no truncation flag.
3. **`GET /api/runs/{id}/events` for a non-existent run → 200 `{"events":null}`**, not 404 (`getRun`/`export` give 404 `RUN_NOT_FOUND`).
4. **The event cursor** is in milliseconds against microseconds in the DB: the last event comes again (confirms DEMO-54, item 8). The UI now tolerates this; the cause stays in the backend.
5. **Idempotency and a busy stand.** `createRun` calls `TryAcquire` before looking up the key, so repeating the same key during an active run gets **409 STAND_BUSY**, not 200 with the existing run (checked on the stand). `docs/07-architecture.md`: "a repeated POST does not create a second run" — this is true, but the answer differs from the expected one.
6. **No notion of a "fixed version".** The backend knows *scenario* versions, not service builds; "before/after" in the UI means different intervention sets with the same seed. This is written in the panel text and in the limitations below.
7. **A window between `COMPLETED` and the release of the stand** (`runRegistered`: `SetOutcome`, then `defer Release`): in theory the next run right after the end can get 409. Not reproduced in the manual check (6 runs in a row); the comparison replays retry the request on `STAND_BUSY`.

## Compliance with the requirements

| Requirement | Assessment | Basis |
|---|---|---|
| FR10 History and timeline: filters by service and type, the selected event reveals the selector and the intervention result | Met | Test `App.flow` (filters, empty result, reset, details with the intervention); events from the live stand |
| FR11 Comparison: digest, the same seed/scenario, separate results, no "fixed" without replays | Met within the "intervention set" model | `compare.test.ts`, `App.flow`: 1 and 2 runs → no conclusion; 3/3 `PASS` → "not observed… not a proof". Digests are not pinned on the stand (`image_digests: {}`), and the UI says so |
| FR12 Export: schema_version, configuration, outcome, links to the events, no secret headers | Partly met | The file contains everything listed (the UI adds the configuration, see discrepancy 1). No secret headers: the event journal does not store headers at all; a test for the absence of `authorization`/`cookie`. Truncation at 10000 events is not excluded |

## What was not checked

- The browser smoke test was done only in Chrome (headless, macOS); Safari, Firefox, touch devices, screen readers and the system save-file dialog were not checked. Contrast and the UX pilot (`docs/08-ux.md`) were not done.
- `TIMEOUT`, `INAPPLICABLE`, `INFRA_ERROR` and cancelling a single run were not reproduced on the live stand (cancelling a reduction and a comparison were reproduced in the browser); the display of the first three was checked only in the code and on the fake controller.
- Node version: the tests use the global `Response`/`AbortController`, so Node ≥ 18 is needed (the UI itself works with the older Node 16).
