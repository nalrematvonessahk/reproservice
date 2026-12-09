import type { Run, Scenario } from "../types";
import { runDurationSeconds, verdictFor } from "../verdict";
import Glyph from "./Glyph";
import { CopyButton, Trunc } from "./Value";

interface Props {
  scenario: Scenario;
  run: Run | null;
  eventCount: number;
  activeCount: number;
  locked: boolean;
  onRunAgain: () => void;
}

export default function Headline({ scenario, run, eventCount, activeCount, locked, onRunAgain }: Props) {
  const verdict = verdictFor(run, scenario, eventCount);
  const seconds = run ? runDurationSeconds(run) : null;

  if (run && run.state === "INFRA_ERROR") {
    const details = [
      `state: ${run.state}`,
      run.stop_reason ? `stop_reason: ${run.stop_reason}` : "",
      `run_id: ${run.run_id}`,
      `version_id: ${run.version_id}`,
      `scenario_id: ${run.scenario_id}`,
    ]
      .filter(Boolean)
      .join("\n");
    return (
      <div className="infra" role="alert">
        <h2>
          <Glyph kind="infra" />
          {verdict.title}
        </h2>
        <p>{verdict.detail}</p>
        <dl className="kv infra-facts">
          <dt>Error code</dt>
          <dd>
            <code>INFRA_ERROR</code>
          </dd>
          {run.stop_reason && (
            <>
              <dt>Reported cause</dt>
              <dd>
                <code>{run.stop_reason}</code>
              </dd>
            </>
          )}
          <dt>Run</dt>
          <dd>
            <Trunc value={run.run_id} max={32} />
          </dd>
          <dt>Correlation id</dt>
          <dd className="muted">Not reported for runs; API errors carry one.</dd>
        </dl>
        <div className="row">
          <button onClick={onRunAgain} disabled={locked}>
            Run again
          </button>
          <CopyButton className="ghost" text={details} label="Copy error details" />
        </div>
      </div>
    );
  }

  const applied = run && run.state === "COMPLETED" && run.outcome !== "INAPPLICABLE";
  return (
    <div className="headline">
      <div className={`state v-${verdict.tone}`}>
        <Glyph kind={verdict.glyph} />
        <span>{run ? verdict.chip : "Ready to run"}</span>
      </div>
      <h2>{verdict.title}</h2>
      <p className="detail-line">{verdict.detail}</p>
      {run && (
        <dl className="meta">
          <div>
            <dt>Run</dt>
            <dd>
              <Trunc value={run.run_id} max={28} />
            </dd>
          </div>
          {seconds !== null && run.state === "COMPLETED" && (
            <div>
              <dt>Duration</dt>
              <dd className="num">{seconds.toFixed(1)} s</dd>
            </div>
          )}
          <div>
            <dt>Faults</dt>
            <dd className="num">{`${activeCount} ${applied ? "applied" : "selected"}`}</dd>
          </div>
          <div>
            <dt>Events</dt>
            <dd className="num">{eventCount}</dd>
          </div>
        </dl>
      )}
      {run?.stop_reason && (
        <p className="oracle">
          <span className="oracle-k">Oracle</span>
          <code>{run.stop_reason}</code>
        </p>
      )}
    </div>
  );
}
