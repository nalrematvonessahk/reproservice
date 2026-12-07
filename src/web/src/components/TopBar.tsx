import type { Run, Scenario } from "../types";
import { isTerminalState } from "../types";
import { verdictFor } from "../verdict";
import Glyph from "./Glyph";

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

export default function TopBar({ scenario, versionId, run, eventCount, locked, onCancel, onNewRun, onRunAgain }: Props) {
  const verdict = scenario ? verdictFor(run, scenario, eventCount) : null;
  const active = run !== null && !isTerminalState(run.state);
  return (
    <header className="top">
      <div className="brand">
        <svg width="22" height="18" viewBox="0 0 22 18" aria-hidden="true" focusable="false">
          <rect x="9" y="0" width="6" height="18" rx="1" fill="var(--marker)" />
          <line x1="0" y1="3" x2="22" y2="3" stroke="var(--ink)" strokeWidth="2" />
          <line x1="0" y1="9" x2="22" y2="9" stroke="var(--ink)" strokeWidth="2" />
          <line x1="0" y1="15" x2="22" y2="15" stroke="var(--ink)" strokeWidth="2" />
        </svg>
        <h1>ReproService</h1>
      </div>
      <div className="context">
        {scenario ? (
          <>
            <span>
              <strong>{scenario.id}</strong>
            </span>
            <span>
              invariant <strong>{scenario.invariant_id}</strong>
            </span>
            {versionId && (
              <span>
                version <code>{versionId}</code>
              </span>
            )}
          </>
        ) : (
          <span>No scenario loaded</span>
        )}
      </div>
      <div className="spacer" />
      {verdict && run && (
        <span className={`verdict-chip v-${verdict.tone}`}>
          <Glyph kind={verdict.glyph} />
          {verdict.chip}
        </span>
      )}
      <div className="row">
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
