import type { Outcome, Run, Scenario } from "./types";
import { isTerminalState } from "./types";
import { explainRun } from "./explain";
import type { GlyphKind } from "./components/Glyph";
import { glyphForRun } from "./components/StatusBadge";

export interface Verdict {
  glyph: GlyphKind;
  tone: "breach" | "pass" | "other" | "run" | "infra" | "muted";
  chip: string;
  title: string;
  detail: string;
}

function toneFor(glyph: GlyphKind): Verdict["tone"] {
  switch (glyph) {
    case "breach":
      return "breach";
    case "pass":
      return "pass";
    case "other":
      return "other";
    case "run":
      return "run";
    case "infra":
      return "infra";
    default:
      return "muted";
  }
}

const CHIP: Record<string, string> = {
  ORIGINAL_FAILURE: "Original failure reproduced",
  PASS: "Invariant held",
  OTHER_FAILURE: "Other failure",
  TIMEOUT: "Timed out",
  INAPPLICABLE: "Fault never applied",
};

const TITLE: Record<string, string> = {
  ORIGINAL_FAILURE: "The invariant {inv} was violated",
  PASS: "The invariant {inv} held",
  OTHER_FAILURE: "A different failure appeared",
  TIMEOUT: "An expected interaction timed out",
  INAPPLICABLE: "A fault was never applied",
};

export function verdictFor(run: Run | null, scenario: Scenario, eventCount: number): Verdict {
  if (!run) {
    return {
      glyph: "neutral",
      tone: "muted",
      chip: "Not run yet",
      title: `Run ${scenario.id}`,
      detail: explainRun(null),
    };
  }
  const glyph = glyphForRun(run.state, run.outcome);
  const tone = toneFor(glyph);
  if (!isTerminalState(run.state)) {
    return {
      glyph,
      tone,
      chip: `Running, ${eventCount} event${eventCount === 1 ? "" : "s"} so far`,
      title: `Running ${scenario.id}`,
      detail: explainRun(run.state, run.outcome),
    };
  }
  if (run.state === "CANCELLED") {
    return { glyph, tone, chip: "Cancelled", title: "The run was cancelled", detail: explainRun(run.state) };
  }
  if (run.state === "INFRA_ERROR") {
    const title = eventCount > 0 ? "The stand failed, so there is no verdict" : "The stand did not start, so nothing was tested";
    return { glyph, tone, chip: "Infra error", title, detail: explainRun(run.state) };
  }
  const outcome = (run.outcome ?? "") as Outcome;
  const key = outcome || "COMPLETED";
  return {
    glyph,
    tone,
    chip: CHIP[key] ?? "Completed",
    title: (TITLE[key] ?? "The run completed").replace("{inv}", scenario.invariant_id),
    detail: explainRun(run.state, run.outcome),
  };
}

export function runDurationSeconds(run: Run): number | null {
  const a = Date.parse(run.created_at);
  const b = Date.parse(run.updated_at);
  if (!Number.isFinite(a) || !Number.isFinite(b) || b < a) return null;
  return (b - a) / 1000;
}
