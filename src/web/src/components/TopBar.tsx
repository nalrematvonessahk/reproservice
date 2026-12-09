import type { Run, Scenario } from "../types";
import { isTerminalState } from "../types";
import { verdictFor } from "../verdict";
import Glyph from "./Glyph";
import { Trunc } from "./Value";

interface Props {
  scenario: Scenario | null;
  versionId: string | null;
  run: Run | null;
  eventCount: number;
  locked: boolean;
  onCancel: () => void;
  onNewRun: () => void;
  onRunAgain: () => void;
}

// The brand mark is the product in miniature: three service lanes and one injected fault.
function Mark() {
  return (
    <svg className="brand-mark" width="24" height="20" viewBox="0 0 24 20" aria-hidden="true" focusable="false">
      <line x1="0" y1="3" x2="24" y2="3" />
      <line x1="0" y1="10" x2="24" y2="10" />
      <line x1="0" y1="17" x2="24" y2="17" />
      <rect x="10" y="0" width="5" height="20" rx="1.5" />
    </svg>
  );
}

export default function TopBar({ scenario, versionId, run, eventCount, locked, onCancel, onNewRun, onRunAgain }: Props) {
  const verdict = scenario ? verdictFor(run, scenario, eventCount) : null;
  const active = run !== null && !isTerminalState(run.state);
  return (
    <header className="top">
      <div className="brand">
        <Mark />
        <h1>ReproService</h1>
      </div>
      <dl className="context">
        {scenario ? (
          <>
            <div>
              <dt className="visually-hidden">Scenario</dt>
              <dd className="ctx-scenario">{scenario.id}</dd>
            </div>
            <div>
              <dt>Invariant</dt>
              <dd>{scenario.invariant_id}</dd>
            </div>
            {versionId && (
              <div className="ctx-version">
                <dt>Version</dt>
                <dd>
                  <Trunc value={versionId} max={18} />
                </dd>
              </div>
            )}
          </>
        ) : (
          <div>
            <dt className="visually-hidden">Scenario</dt>
            <dd className="ctx-empty">No scenario loaded</dd>
          </div>
        )}
      </dl>
      <div className="top-end">
        {verdict && run && (
          <span className={`verdict-chip v-${verdict.tone}`}>
            <Glyph kind={verdict.glyph} />
            {verdict.chip}
          </span>
        )}
        {active && (
          <button className="ghost" onClick={onCancel}>
            Cancel run
          </button>
        )}
        {run && run.state === "INFRA_ERROR" && (
          <button onClick={onRunAgain} disabled={locked}>
            Run again
          </button>
        )}
        {run && isTerminalState(run.state) && run.state !== "INFRA_ERROR" && (
          <button className="ghost" onClick={onNewRun} disabled={locked}>
            Start a different run
          </button>
        )}
      </div>
    </header>
  );
}
