import type { Outcome, Run, Scenario } from "./types";
import { isTerminalState } from "./types";
import { explainRun } from "./explain";
import type { GlyphKind } from "./components/Glyph";
import { glyphForRun } from "./components/StatusBadge";
import { msg, t, tn } from "./i18n";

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
  ORIGINAL_FAILURE: msg("Original failure reproduced"),
  PASS: msg("Invariant held"),
  OTHER_FAILURE: msg("Other failure"),
  TIMEOUT: msg("Timed out"),
  INAPPLICABLE: msg("Fault never applied"),
};

const TITLE: Record<string, string> = {
  ORIGINAL_FAILURE: msg("The invariant {inv} was violated"),
  PASS: msg("The invariant {inv} held"),
  OTHER_FAILURE: msg("A different failure appeared"),
  TIMEOUT: msg("An expected interaction timed out"),
  INAPPLICABLE: msg("A fault was never applied"),
};

export function verdictFor(run: Run | null, scenario: Scenario, eventCount: number): Verdict {
  if (!run) {
    return {
      glyph: "neutral",
      tone: "muted",
      chip: t("Not run yet"),
      title: t("Run {id}", { id: scenario.id }),
      detail: explainRun(null),
    };
  }
  const glyph = glyphForRun(run.state, run.outcome);
  const tone = toneFor(glyph);
  if (!isTerminalState(run.state)) {
    return {
      glyph,
      tone,
      chip: tn(eventCount, "Running, {n} event so far", "Running, {n} events so far"),
      title: t("Running {id}", { id: scenario.id }),
      detail: explainRun(run.state, run.outcome),
    };
  }
  if (run.state === "CANCELLED") {
    return { glyph, tone, chip: t("Cancelled"), title: t("The run was cancelled"), detail: explainRun(run.state) };
  }
  if (run.state === "INFRA_ERROR") {
    const title = eventCount > 0 ? t("The stand failed, so there is no verdict") : t("The stand did not start, so nothing was tested");
    return { glyph, tone, chip: t("Infra error"), title, detail: explainRun(run.state) };
  }
  const outcome = (run.outcome ?? "") as Outcome;
  const key = outcome || "COMPLETED";
  return {
    glyph,
    tone,
    chip: t(CHIP[key] ?? msg("Completed")),
    title: t(TITLE[key] ?? msg("The run completed"), { inv: scenario.invariant_id }),
    detail: explainRun(run.state, run.outcome),
  };
}

export function runDurationSeconds(run: Run): number | null {
  const a = Date.parse(run.created_at);
  const b = Date.parse(run.updated_at);
  if (!Number.isFinite(a) || !Number.isFinite(b) || b < a) return null;
  return (b - a) / 1000;
}
