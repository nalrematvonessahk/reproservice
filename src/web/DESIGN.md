# ReproService web UI: design

Status: **implemented** (DEMO-68). The running app in `src/` follows this file; checked with screenshots at 1440 and 390 px in light and dark. Checked on 8 December 2026 against the live Docker stand in headless Edge at 1440 and 390 px, light and dark: empty, original failure, reduced, verify, export (infra error at 390 px light only), keyboard focus, no horizontal overflow, no console errors (DEMO-70). The running state was not captured because a demo run finishes in under a second. Not checked on real phones.

Visual reference: [`prototype/redesign.html`](../../prototype/redesign.html) — open it in a browser. It is a clickable mockup on sample data from `src/examples/multi-fault-demo.json`. Steps ①–④ and the state switcher under it show every screen. When this document and the mockup disagree, this document wins.

## Brief

- **Job of the screen:** make the causal story legible — *which fault, applied to which request, caused which violation* — and keep every verdict next to its evidence.
- **Audience:** backend/QA engineers; a diploma commission watching a 5-minute demo of *load scenario → run → find the event → reduce → compare → export*.
- **Signature element:** the trace lanes. Everything else stays quiet.

## Tokens

Define as CSS custom properties on `:root`, with a dark set under `@media (prefers-color-scheme: dark)`. Components use tokens only, never literals.

| Token | Light | Dark | Role |
|---|---|---|---|
| `--ink` | `#1C2127` | `#E6E9ED` | text, primary buttons, current step |
| `--ink-2` | `#48515C` | `#B5BCC5` | secondary text, arrows on lanes |
| `--ink-3` | `#5F6874` | `#959EA9` | labels, ticks; ≥4.5:1 on `--paper` and `--surface` |
| `--paper` | `#F4F5F7` | `#14181D` | page background, hovered/selected rows |
| `--surface` | `#FFFFFF` | `#1B2026` | workspace |
| `--rule` / `--rule-2` | `#D5D9DF` / `#E7EAEE` | `#343B44` / `#262C33` | pane dividers / row dividers |
| `--marker` | `#F2C230` | `#E2B42B` | **only** "we injected a fault here" |
| `--on-marker` | `#1C2127` | `#14181D` | text on marker |
| `--breach` (+`-soft`) | `#B42318` / `#FBEAE7` | `#F2735F` / `#3A1E1A` | ORIGINAL_FAILURE, invariant violated, dropped |
| `--pass` (+`-soft`) | `#1F7A4D` / `#E3F2E9` | `#5DC08B` / `#15301F` | PASS |
| `--other` | `#9A5806` | `#E3A452` | OTHER_FAILURE, faulted (delayed/errored) |
| `--focus` | `#2F6FEB` | `#7AA2FF` | focus ring, 2px |

Spacing 4 / 8 / 12 / 16 / 24 / 32. Radius by role: 0 for panes, 2 for marker, 4 for inputs/tally cells, 6 for buttons. No shadows, no gradients.

**Type**
- **Barlow** 400/500/600/700: the whole UI.
- **IBM Plex Mono** 400/500: only copyable data (ids, digests, selectors, paths, JSON).
- Scale: 13 / 14 / 15 (body) / 18 / 24. Sentence case everywhere, no all-caps labels.
- Self-host both via `@fontsource/barlow` and `@fontsource/ibm-plex-mono` (they install on Node 18+, the version the web UI requires). No CDN at runtime: the stand may run offline.

## Layout

```
top bar:   brand mark + ReproService | scenario id, invariant, version | verdict glyph+text | actions
steps:     ① Run ── ② Reduce ── ③ Verify fix ── ④ Export     (real sequence; current underlined)
workspace: Faults pane 280px | centre (headline, lanes, table) | detail pane 340px
```
- **≤1180px:** the detail pane moves under the centre.
- **≤760px:**
  - one column; the Faults pane collapses (`<details>`);
  - the events table becomes stacked rows;
  - the lanes scroll horizontally in their own container;
  - touch targets are ≥44px.

## Screens and what real data feeds them

The mockup's sample text (ord-7781, digests, "charged twice") is illustrative. **The app must not invent specifics the API does not return.** Build every line from `Run`, `RunEvent[]`, `Scenario`, `ReduceResult` and `summarizeRepeats()`.

**Empty (no scenario).**
- Centre: "Load a failure scenario", the built-in examples as rows, a JSON textarea, upload.
- Replaces the current `ScenarioPanel` + empty card.

**① Run.**
- **Headline:** outcome glyph + `explainRun()` wording + invariant id + run id + duration.
- **Trace lanes:** one lane per service in `source ∪ target`.
  - x is `monotonic_offset_ms` on a piecewise scale: the first dense window is wide, the rest compressed, with a visible break mark.
  - `request`: solid arrow source→target.
  - `response`: dashed arrow back.
  - `fault` with result `dropped`: marker band + ✕ on the swallowed response (`parent_event_id`).
  - `faulted` request with a delay action: marker band as wide as the delay.
  - The violation triangle sits at the end of the run on the lane of the service that owns the invariant if known, else on the first lane.
  - Every mark is focusable and selects the event.
- **Events table:** keeps the existing filters by service / phase / result (FR10). Results are coloured by `--breach` / `--other` / `--ink-2`, and the action id is shown as a marker chip.
- **Running:** same view, events append into the lanes (the only ambient motion, off under reduced motion), a dotted "now" line, Cancel in the top bar. No pulsing badges.

**Detail pane.**
- Selected event: route, request, attempt, phase, result, the intervention that fired (marker), the swallowed parent, full selector in mono.
- **Cause chain:** fault event → its parent response → later attempts of the same `logical_operation + source + target + method + path` → outcome.
  - Build it only from events that exist. If a link can't be established from the data, end the chain there; don't guess.

**② Reduce.**
- **Faults pane changes in place:** "Reduced to N of M faults in K runs"; dropped faults are struck through with "Not needed"; kept ones are marked "Needed".
- **Centre:** algorithm, numbers row (faults kept, runs used of budget, confirmed, time) from `ReduceResult`. Show the trial table only if the API returns per-trial data. Today it returns totals only, so show totals and `explainStopReason()` rather than a fabricated table.
- **Lanes:** a removed fault's marker becomes a dashed outline.
- `unstable`, budget exhausted, and cancelled each get their own headline wording.

**③ Verify fix.**
- **Two columns, before and after:** version id + image digests from `Environment.image_digests`.
- **Tally row:** one cell per run, `▲` on `--breach-soft` / `○` on `--pass-soft`, plus a distinct cell for other outcomes. Counts are always in text next to it.
- **Wording comes from `summarizeRepeats()`.** Never "fixed", "fix holds" or "survives". At best: "Original failure not observed in N of N runs. Evidence for these runs only." Below `MIN_REPEATS_FOR_CONCLUSION` there is no conclusion line.

**④ Export.**
- Checklist of what the file contains (run, N events, scenario, reduction if any, "secret headers removed by the controller").
- JSON preview, Download JSON, Copy.
- Content comes from `exportDoc.ts` unchanged.

**Infra error.**
- Bordered block with `role="alert"`: "The stand did not start, so nothing was tested". It shows the error code + correlation id, then Run again / Copy error details.
- It must never look like a scenario verdict.

## Status vocabulary (never colour alone)

| State | Glyph | Colour |
|---|---|---|
| ORIGINAL_FAILURE | ▲ filled triangle | breach |
| PASS | ○ ring | pass |
| OTHER_FAILURE | ◆ diamond | other |
| TIMEOUT | ◌ dashed ring | ink-2 |
| INAPPLICABLE | — dash | ink-3 |
| RUNNING / VALIDATING / RESETTING / ASSERTING | dashed ring + state word | ink-3 |
| CANCELLED | ■ square outline | ink-3 |
| INFRA_ERROR | ✕ | ink, bordered block |

The text label is always present next to the glyph.

## Principles

1. Hierarchy comes from the grid and type, not cards. Borders only where they separate something.
2. Yellow marker means "we tampered here" and nothing else.
3. Every verdict sits next to its evidence: counts, event id, selector.
4. One motion: events drawing into the lanes during a run.
5. Copy in sentence case, active verbs, one name per action across the flow.

## Do not

- Bring back `REPRODUCE · REDUCE · VERIFY`-style chrome or all-caps tracked labels.
- Use pill badges, a navy header, teal buttons, Inter, or identical rounded cards per section.
- Use the marker colour for anything except injected faults.
- Use monospace for decoration.
- Use an `→` suffix on buttons.

## Implementation notes

- **Scope:** redesign is markup + CSS. Keep `App.tsx` state flow, `api.ts`, `hooks.ts`, `events.ts`, `compare.ts`, `exportDoc.ts`, `explain.ts` behaviour as is. The step strip is derived state: ① available after a scenario loads, ② after a terminal run, ③ after COMPLETED, ④ after any terminal run. It is not a new router.
- **New component:** `TraceLanes.tsx`, a pure SVG, no chart library. Put the scale and lane assignment in a pure function so it can be unit-tested.
- **Tests:**
  - `styles.test.ts` checks contrast and keyboard rules. These are requirements: re-point them at the new tokens/selectors, keep the thresholds.
  - Component tests that match old class names or headings ("3. Event timeline") get updated to the new structure.
  - `a11y.test.tsx` must stay green.
- **Done means:** `npm test` and `npm run build` pass in `src/web`. Then run the app against the stand, take screenshots at 1440 and 390, in light and dark, for empty, running, original failure with an event selected, reduced, verify, and infra error, and fix what doesn't match this document before calling it done.
