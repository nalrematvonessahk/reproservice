import { useState } from "react";
import type { Run, Scenario } from "../types";
import { runDurationSeconds, verdictFor } from "../verdict";
import { Copy, RotateCcw } from "lucide-react";
import Glyph from "./Glyph";
import { t, tn } from "../i18n";

interface Props {
  scenario: Scenario;
  run: Run | null;
  eventCount: number;
  activeCount: number;
  locked: boolean;
  onRunAgain: () => void;
}

export default function Headline({ scenario, run, eventCount, activeCount, locked, onRunAgain }: Props) {
  const [copied, setCopied] = useState(false);
  const verdict = verdictFor(run, scenario, eventCount);
  const seconds = run ? runDurationSeconds(run) : null;

  async function copyDetails() {
    if (!run) return;
    const details = [`run_id: ${run.run_id}`, `state: ${run.state}`, run.stop_reason ? `stop_reason: ${run.stop_reason}` : "", `version_id: ${run.version_id}`]
      .filter(Boolean)
      .join("\n");
    try {
      await navigator.clipboard.writeText(details);
      setCopied(true);
    } catch {
      setCopied(false);
    }
  }

  if (run && run.state === "INFRA_ERROR") {
    return (
      <div className="infra" role="alert">
        <span className="icon-box" aria-hidden="true">
          <Glyph kind="infra" size={20} />
        </span>
        <h2>{verdict.title}</h2>
        <p>{verdict.detail}</p>
        <dl className="facts plain">
          <dt>state</dt>
          <dd>
            <code>INFRA_ERROR</code>
          </dd>
          {run.stop_reason && (
            <>
              <dt>stop_reason</dt>
              <dd>
                <code>{run.stop_reason}</code>
              </dd>
            </>
          )}
          <dt>run_id</dt>
          <dd>
            <code>{run.run_id}</code>
          </dd>
        </dl>
        <div className="row">
          <button onClick={onRunAgain} disabled={locked}>
            <RotateCcw size={14} aria-hidden />
            {t("Run again")}
          </button>
          <button className="secondary" onClick={copyDetails}>
            <Copy size={14} aria-hidden />
            {copied ? t("Copied") : t("Copy error details")}
          </button>
        </div>
      </div>
    );
  }

  return (
    <div data-guide="verdict" className={`headline v-${verdict.tone}`}>
      <span className="icon-box" aria-hidden="true">
        <Glyph kind={verdict.glyph} size={20} />
      </span>
      <div className="headline-body">
      <div className={`state v-${verdict.tone}`}>{run ? verdict.chip : t("Ready")}</div>
      <h2>{verdict.title}</h2>
      <p>{verdict.detail}</p>
      {run && (
        <p className="meta">
          {t("Run")} <code>{run.run_id}</code>
          {seconds !== null && run.state === "COMPLETED" ? ` ${t("finished in {s} s", { s: seconds.toFixed(1) })}` : ""}
          {" "}
          {run.outcome === "INAPPLICABLE" || run.state !== "COMPLETED"
            ? tn(activeCount, "with {n} fault selected.", "with {n} faults selected.")
            : tn(activeCount, "with {n} fault applied.", "with {n} faults applied.")}
        </p>
      )}
      {run?.stop_reason && (
        <p className="meta">
          <code>{run.stop_reason}</code>
        </p>
      )}
      </div>
    </div>
  );
}
