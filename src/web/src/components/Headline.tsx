import { useState } from "react";
import type { Run, Scenario } from "../types";
import { runDurationSeconds, verdictFor } from "../verdict";
import Glyph from "./Glyph";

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
        <h2>
          <Glyph kind="infra" />
          {verdict.title}
        </h2>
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
            Run again
          </button>
          <button className="ghost" onClick={copyDetails}>
            {copied ? "Copied" : "Copy error details"}
          </button>
        </div>
      </div>
    );
  }

  return (
    <div className="headline">
      <div className={`state v-${verdict.tone}`}>
        <Glyph kind={verdict.glyph} />
        {run ? verdict.chip : "Ready"}
      </div>
      <h2>{verdict.title}</h2>
      <p>{verdict.detail}</p>
      {run && (
        <p className="meta">
          Run <code>{run.run_id}</code>
          {seconds !== null && run.state === "COMPLETED" ? ` finished in ${seconds.toFixed(1)} s` : ""}
          {` with ${activeCount} fault${activeCount === 1 ? "" : "s"} ${run.outcome === "INAPPLICABLE" || run.state !== "COMPLETED" ? "selected" : "applied"}.`}
        </p>
      )}
      {run?.stop_reason && (
        <p className="meta">
          <code>{run.stop_reason}</code>
        </p>
      )}
    </div>
  );
}
