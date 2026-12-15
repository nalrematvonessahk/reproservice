# ReproService web UI: design

Status: **approved on 10 December 2026, mostly implemented (see the end of this file).** This replaces the light Barlow design of DEMO-68 (2 December 2026). Parts of the app that already follow this file are listed under "Implementation status" at the end.

Source of truth for visuals: [`design/reproservice.pen`](../../design/reproservice.pen), opened in pen.dev. When this file and the canvas disagree, this file wins; fix the canvas in the same change. The older mockups (`prototype/redesign.html`, `prototype/index.html`, the `Archive · v1` pages in the .pen file) are superseded and kept only for history.

| Page in the .pen file | What it holds |
|---|---|
| 01 Design system | tokens, type, components, the indicator rule, the screen map (route + API per screen), the `States` board (every verdict and reduction outcome), the `Feedback & overlays` board (toast, dialog, offline banner, tooltip, focus ring, command palette, skeleton, empty state, menu, select, input error, pagination, progress) |
| 02 Core app | desktop 1440: Overview, Scenarios, Import, Scenario editor, Run live, Run result, Reduction, Compare versions, Runs history, Export, Infra error, Environment mismatch |
| 03 Stand & config | Connect your stand, Environment, Invariants, Routes, Profiles (future) |
| 04 Experiments & CI | Campaigns, Campaign detail, CI & API keys (future) |
| 05 Product & SaaS | Landing, Sign in, Workspace settings, Plans (future) |
| 06 Mobile | mobile shell components, 18 screens at 390 × 844, tablet Run result at 1024 |

## Brief

- **Job of the screen:** make the causal story legible: *which fault, applied to which request, caused which violation*. Keep every verdict next to its evidence.
- **Audience:** backend and QA engineers; a diploma commission watching the path *load scenario → run → find the event → reduce → verify fix → export*.
- **Character:** a dark developer tool. Dense, calm, precise. Think trace viewers and issue trackers, not marketing dashboards.

## Tokens

One dark theme. Define them as CSS custom properties on `:root`; components use tokens only, never literals.

| Token | Value | Role |
|---|---|---|
| `--bg` | `#0A0C0F` | page background |
| `--panel` | `#0F1216` | sidebar, cards, tables |
| `--panel-2` | `#151920` | raised: selected row, menus, sheets, dialog footer |
| `--panel-3` | `#1C212A` | active nav item, active segment, skeleton bars |
| `--line` | `#232933` | borders between areas |
| `--line-2` | `#1A1F27` | row dividers |
| `--fg` | `#E9ECF1` | primary text, primary button fill |
| `--fg-2` | `#A4ADBA` | secondary text |
| `--fg-3` | `#7E8896` | labels, timestamps; ≥4.5:1 on `--panel-3` |
| `--on-light` | `#0A0C0F` | text on `--fg` (primary button) |
| `--fault` (+`-soft` `#F5B83D1F`) | `#F5B83D` | **an injected fault**; also the brand mark and the active nav icon. Nothing else. |
| `--breach` (+`-soft` `#FF6B5E1F`) | `#FF6B5E` | ORIGINAL_FAILURE, invariant violated, dropped, destructive actions |
| `--pass` (+`-soft` `#3FD68F1A`) | `#3FD68F` | PASS, valid, confirmed, redaction done |
| `--other` (+`-soft` `#C792FF1F`) | `#C792FF` | OTHER_FAILURE; second series in charts |
| `--info` (+`-soft` `#6EA8FE1F`) | `#6EA8FE` | running, progress, focus ring, first series in charts |
| `--slot-empty` | `#5E6879` | outline of empty or inactive slots; ≥3:1 on `--panel` and `--panel-2` |
| `--neutral-line` | `#4A5363` | border of neutral badges and the infra block |

Soft fills sit under a 1 px border of the same hue at about 33 % alpha (`#FF6B5E55` and so on).

**Type.** Geist for the UI, Geist Mono only for copyable data (ids, digests, selectors, paths, JSON, durations in the trace). Self-host via `@fontsource/geist` and `@fontsource/geist-mono`; no CDN, the stand may run offline. Scale: 11 / 12 / 13 (body) / 14 / 15 / 18 / 22 / 32. Headings 600 with negative tracking (-0.4 at 22, -0.8 at 32). Sentence case everywhere.

**Spacing** 4 / 8 / 12 / 16 / 20 / 24 / 32 / 40 / 64. **Radius** 6 (menu items, small boxes) / 7–8 (inputs, buttons, segments) / 10 (cards, tables) / 12 (verdict banners) / 14 (dialogs, palette) / 18 (top of a bottom sheet). **Shadow** only on overlays: toast, menu, dialog, palette, sheet.

## Rules that are not negotiable

1. **Indicators are never dark on dark.** An empty or inactive slot (tally cell, progress track, state bar, matrix cell, kept-fault bar) is drawn as a 1.5 px `--slot-empty` outline, never as a dark fill. Neutral badges get `--panel-2` fill, `--neutral-line` border and `--fg-2` text.
2. **Amber means "we injected a fault here".** Besides faults it marks only the brand logo and the icon of the active navigation item; it is never used for warnings, selection or emphasis.
3. **Never colour alone.** Every state has a glyph and a word next to the colour (table below).
4. **Every verdict sits next to its evidence:** expected and actual counts, the event, the selector, the run id.
5. **No invented specifics.** Every line on screen is built from `Run`, `RunEvent[]`, `Scenario`, `ReduceResult`, `summarizeRepeats()` and other API data. Sample values in the .pen file (order ids, digests, the "after" column on Compare, API keys, prices) are illustrative.
6. **Comparison never says "fixed".** At best: "Original failure not observed in N of N runs. Evidence for these runs only." No conclusion line below `MIN_REPEATS_FOR_CONCLUSION`.

## Status vocabulary

| State | Icon (lucide) | Colour | Badge tone |
|---|---|---|---|
| ORIGINAL_FAILURE | `triangle-alert` | breach | breach |
| PASS | `circle-check` | pass | pass |
| OTHER_FAILURE | `diamond` | other | other |
| TIMEOUT | `hourglass` | fg-2 | timeout (neutral) |
| INAPPLICABLE | `minus` | fg-3 | inapplicable (neutral) |
| RUNNING / VALIDATING / RESETTING / ASSERTING | `loader` + state word | info | running |
| CANCELLED | `square` | fg-2 | neutral |
| INFRA_ERROR | `server-crash` | fg, bordered `--neutral-line` block | infra |

Reduction outcomes: minimal and confirmed (pass, `circle-check`), run budget exhausted and time budget exhausted (`gauge`, neutral), unstable (`activity`, other), nothing to reduce (`minus`, neutral), cancelled (`square`, neutral). Wording comes from `explainStopReason()`.

## Shell and breakpoints

```
≥1180  sidebar 240 (brand, workspace + stand status, nav, user) | top bar 52 (crumbs, actions) / content
760–1179  icon rail 60 | top bar / content; on Run result the detail pane is a 340 px column on the right
<760   top bar 56 (back or logo, title + mono sub, one action) / content / tab bar 76 (Home, Scenarios, Runs, Campaigns, More)
        page actions move to a bottom action bar; detail, export and filters open as bottom sheets
```

Touch targets ≥44 px under 760 px. Focus ring: 2 px `--info`, 2 px offset, on every interactive element, never removed. `prefers-reduced-motion` turns off the skeleton shimmer and event fade-in.

## Screens and routes

Routes are hash routes (`#/runs/…`) handled by a small in-app router; no router dependency.

| Screen | Route | Data today |
|---|---|---|
| Overview | `#/` | runs started from this browser (local history), built-in examples |
| Scenarios | `#/scenarios` | built-in examples + scenarios loaded in this browser |
| Load a scenario | `#/scenarios/new` | `POST /api/scenarios` (validation errors inline, path + message) |
| Scenario | `#/scenarios/:id` | the scenario JSON held by the client; Run → `POST /api/runs` |
| Run (live, result, infra error) | `#/runs/:id` | `GET /api/runs/{id}`, `/events`, `POST /cancel` |
| Reduction | `#/runs/:id/reduce` | `POST /api/runs/{id}/reduce`, `GET /api/reductions/{id}`; totals only, no per-trial table until the API returns it |
| Verify fix | `#/runs/:id/verify` | repeated `POST /api/runs` with the chosen faults, `summarizeRepeats()` |
| Export | sheet or dialog over `#/runs/:id` | `GET /api/runs/{id}/export`, `exportDoc.ts` |
| Runs | `#/runs` | `GET /api/runs` (paged, newest first), enriched with this browser's history; falls back to that history, labelled as such, when the controller cannot be reached |

Overview and the command palette still read the browser's history and say "Runs from this browser". Runs reads the controller's list (11 December 2026); a run started elsewhere opens through `GET /api/versions/{id}`. Screens on pages 03–05 of the .pen file (stand config, campaigns, CI keys, landing, sign in, workspace, plans) are **not built** until their APIs exist; they do not appear in the navigation.

### Run result (the signature screen)

- **Verdict banner**: icon, invariant id + "violated" / outcome wording from `explainRun()`, sub line with expected, actual, event count, duration.
- **Segments**: Trace / Faults N / Oracle.
- **Trace**: one row per event, time in mono on the left, a mark (✕ dropped in breach, amber bar for delayed or errored, dot for forwarded), request in mono, route, result word. The selected row has `--panel-2` fill and a 2 px amber left edge. The oracle row closes the list with a breach-soft fill. The existing trace lanes (`TraceLanes.tsx`) stay available above the list on wide screens.
- **Detail pane** for the selected event: route, at, upstream status, result, the fault that fired (amber soft block with chip + intervention id), then the cause chain built only from events that exist (`chain.ts`).
- Actions: Export, Reduce faults (primary). While running: Cancel run (danger), with a confirm dialog.

### Reduction

Verdict banner ("Reduced to N of M faults"), numbers (runs used / budget, confirmations, time), the faults list with Needed (breach) / Not needed (struck through, fg-3), and the action Verify fix.

### Verify fix

"Held constant" block, then Before and After columns with a tally of one cell per run (breach-soft ▲, pass-soft ○, empty cells outlined) and the count in words.

## Components

Button (primary = `--fg` fill with `--on-light` text; secondary = `--panel-2` + `--line` border; ghost; danger = breach), Status badge (tones above), Fault chip (amber soft + `zap` icon), Kbd, Mono tag, Input (label above, 34 px box, error border breach + message below), Select, Segmented control, Sidebar, Mobile top bar, Mobile tab bar, Bottom sheet, Toast (success, error, info), Confirm dialog, Offline banner ("Cannot reach the controller at …", retry), Tooltip (`--fg` fill, dark text), Command palette (⌘K / Ctrl K: scenarios, runs, actions), Skeleton table, Empty state (dashed `--slot-empty` outline, icon, title, one line, one action), Menu, Pagination, Progress bar.

## Do not

- Use a light theme, gradients, glass, glow, emoji, or decorative icons.
- Use amber for anything but injected faults and the logo.
- Fill an empty indicator with a dark colour.
- Use monospace as decoration, or all-caps tracked labels.
- Put identical cards around every section; hierarchy comes from layout and type.
- Show a screen from pages 03–05 as working before its API exists.

## Implementation notes

- Redesign is markup and CSS plus the shell and router. Keep the behaviour of `api.ts`, `hooks.ts`, `events.ts`, `compare.ts`, `exportDoc.ts`, `chain.ts`, `lanes.ts`, `verdict.ts`, `explain.ts`.
- Local history (`history.ts`) stores run ids, scenario id, outcome and time in `localStorage`; it is a convenience, not evidence.
- Tests: `styles.test.ts` (contrast, focus), `a11y.test.tsx`, FR10 filters, FR11 wording and NFR05 distinct states stay; re-point them at the new tokens and structure, keep the thresholds.
- Done means `npm test`, `npm run typecheck` and `npm run build` pass, then screenshots against the stand at 1440, 1024 and 390: empty, running, original failure with an event selected, reduced, verify, export, infra error.

## Implementation status

10 December 2026, branch `ui-dark-redesign`.

Implemented:
- Tokens, Geist Sans / Geist Mono (self-hosted), lucide icons for status glyphs.
- Shell: sidebar at 1180 px and up, icon rail from 760 to 1179 px, top bar and tab bar below 760 px; skip link; offline banner from the controller health check.
- Routes: Overview, Scenarios, Load a scenario, Run (workbench), Runs, not found.
- Overview and Scenarios pages fed by a local run history in the browser; Runs fed by `GET /api/runs`, with that history adding the invariant, offered faults and reduction result.
- Confirm dialog (clear history).
- Command palette (Ctrl K / ⌘K, or Search in the sidebar): pages, built-in examples, the last 8 runs.
- Toasts (success, error, info) for a finished run, a reduction, export copy and download, and clearing the history; at most three on screen, six seconds each, one polite live region.
- Event detail as a bottom sheet at 760 px and below: opens when an event is picked, focus moves to its close button, Escape or the scrim closes it.
- Workbench restyled: top bar with verdict chip, step strip, faults pane, headline, trace lanes, events table, event detail, Reduce, Verify fix, Export. On tablet and mobile the result comes first, then detail, then faults.

Checked: `npm test` (23 files, 203 tests passed, 4 skipped), `npm run typecheck`, `npm run build`; the multi-fault example was run, reduced, compared and exported against the local stand and checked by eye at 1440, 1024 and 390 px.

Not yet: export as a bottom sheet on mobile (Export stays a full-width step there), sign-in and landing screens (the controller has no accounts and listens on 127.0.0.1 only), campaign screens (the DEMO-50 campaign runs from `tests/experiment`, the controller has no campaign API).

## Guided demo (15 December 2026)

A walkthrough of `multi-fault-demo` on the real page, started from the sidebar, the Overview page or the command palette. The script is `src/guide.ts`, the card is `src/components/Guide.tsx`; targets are marked with `data-guide`.

- Each step says what is on the screen, where the data goes and why it is done, and shows which parts of the system take part.
- The card is not modal. The user presses the real controls; an action step continues by itself only after the action succeeded, and says what to do when it ended differently.
- The outline uses `--focus`, never `--fault`: amber stays reserved for injected faults. No new tokens.
- On narrow screens the card is docked above the tab bar.
- Not drawn in `design/reproservice.pen` yet.

## Languages (15 December 2026)

The interface is in English, Russian and Kazakh. The switch is at the right end of the top bar; the first visit follows the browser language, later visits the saved choice.

- The English text in the code is the key: `t("Start run")`. Translations are in `src/locales.ts`, the mechanism in `src/i18n.ts`. `i18n.test.tsx` fails on a text without a translation, an unused one or a lost parameter.
- Not translated on purpose: ids, states and outcomes named by the controller (`ORIGINAL_FAILURE`, `stop_reason`), event phases and results, error messages from the controller, and the exported JSON. They must match the API and the report.
- Geist comes from `@fontsource/geist`, which has the Cyrillic and Kazakh letters; the older `geist-sans` package is Latin only.
- Russian and Kazakh labels are longer than English ones: check new controls in all three languages at 390 px.
