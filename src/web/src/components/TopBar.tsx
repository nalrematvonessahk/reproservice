import { RotateCcw, Plus, Square } from "lucide-react";
import type { Run, Scenario } from "../types";
import { isTerminalState } from "../types";
import { verdictFor } from "../verdict";
import Glyph from "./Glyph";
import { LogoMark } from "./Shell";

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
      <h1 className="top-brand">
        <LogoMark size={20} />
        <span className="sr-only">ReproService</span>
      </h1>
      <div className="crumbs context">
        <span className="crumb">Run</span>
        {scenario ? (
          <>
            <span className="crumb current">
              <code>{scenario.id}</code>
            </span>
            <span className="top-sub">
              invariant <code>{scenario.invariant_id}</code>
              {versionId && (
                <>
                  {" "}
                  · version <code>{versionId}</code>
                </>
              )}
            </span>
          </>
        ) : (
          <span className="crumb current">No scenario loaded</span>
        )}
      </div>
      <div className="spacer" />
      {verdict && run && (
        <span className={`verdict-chip v-${verdict.tone}`}>
          <Glyph kind={verdict.glyph} />
          {verdict.chip}
        </span>
      )}
      <div className="row top-actions">
        {active && (
          <button className="danger" onClick={onCancel}>
            <Square size={14} aria-hidden />
            Cancel run
          </button>
        )}
        {run && run.state === "INFRA_ERROR" && (
          <button onClick={onRunAgain} disabled={locked}>
            <RotateCcw size={14} aria-hidden />
            Run again
          </button>
        )}
        {run && isTerminalState(run.state) && run.state !== "INFRA_ERROR" && (
          <button className="secondary" onClick={onNewRun} disabled={locked}>
            <Plus size={14} aria-hidden />
            Start a different run
          </button>
        )}
      </div>
    </header>
  );
}
