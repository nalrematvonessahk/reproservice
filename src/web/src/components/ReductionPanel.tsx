import { useState } from "react";
import type { ReduceAlgorithm, ReduceResult, Run } from "../types";
import { explainStopReason } from "../explain";
import type { ErrorView } from "../api";
import EnvironmentMismatch from "./EnvironmentMismatch";
import Glyph from "./Glyph";

interface Props {
  run: Run | null;
  onReduce: (algorithm: ReduceAlgorithm) => void;
  // FR09: a reduction runs inside one long HTTP request; cancelling it goes through
  // POST /api/runs/{parent run id}/cancel, so the parent run's Cancel button (disabled
  // once the run is COMPLETED) cannot do it.
  onCancel: () => void;
  busy: boolean;
  result: ReduceResult | null;
  totalFaults?: number;
  error: ErrorView | null;
  onRepin?: () => void;
  repinBusy?: boolean;
}

const BUDGET_EXHAUSTED = new Set(["BUDGET_EXHAUSTED_RUNS", "BUDGET_EXHAUSTED_SECONDS"]);

const ALGORITHMS: { value: ReduceAlgorithm; hint: string }[] = [
  { value: "ddmin", hint: "Delta debugging: removes halves, then smaller chunks." },
  { value: "sequential", hint: "Tries removing one fault at a time, in order." },
  { value: "dependency_aware", hint: "Like sequential, but keeps a fault's dependencies with it." },
];

function headlineFor(r: ReduceResult, kept: string): { title: string; tone: string } {
  const confirmed = r.confirmed ?? true;
  if (r.stop_reason === "INFRA_ERROR") return { title: "The stand failed during reduction", tone: "infra" };
  if (r.stop_reason === "UNSTABLE_ORIGINAL" || r.unstable) {
    return { title: "The original failure is not stable, so the set was not reduced", tone: "other" };
  }
  if (r.stop_reason === "ORIGINAL_NOT_REPRODUCED") return { title: "The original failure did not reproduce, so there is nothing to reduce", tone: "muted" };
  if (!confirmed) return { title: "No reduced set was confirmed", tone: "muted" };
  if (r.stop_reason === "CANCELLED") return { title: `Reduction cancelled; the best confirmed candidate keeps ${kept}`, tone: "muted" };
  if (BUDGET_EXHAUSTED.has(r.stop_reason)) return { title: `Budget exhausted; the best candidate so far keeps ${kept}`, tone: "other" };
  return { title: `Reduced to ${kept}`, tone: "done" };
}

export default function ReductionPanel({ run, onReduce, onCancel, busy, result, totalFaults, error, onRepin, repinBusy }: Props) {
  const [algorithm, setAlgorithm] = useState<ReduceAlgorithm>("ddmin");
  const canReduce = run !== null && run.state === "COMPLETED";
  // result.confirmed === false: even the full set was not confirmed, so the "accepted"
  // list is only the input, not a reduced result.
  const confirmed = result?.confirmed ?? true;
  const oneMinimal = result?.one_minimal ?? result?.stop_reason === "minimal";
  const keptCount = result?.accepted_intervention_ids.length ?? 0;
  const kept = `${keptCount}${totalFaults !== undefined ? ` of ${totalFaults}` : ""} fault${(totalFaults ?? keptCount) === 1 ? "" : "s"}`;
  const head = result ? headlineFor(result, kept) : null;
  const hint = ALGORITHMS.find((a) => a.value === algorithm)?.hint;

  return (
    <section className="reduce step-panel" aria-labelledby="reduce-h">
      <div className="section-title">
        <h2 id="reduce-h">Reduce</h2>
      </div>
      <p className="lead">
        Finds a 1-minimal subset of the active faults that still reproduces ORIGINAL_FAILURE under the same conditions. Not
        available until the run has reached a verdict.
      </p>

      <div className="controls">
        <div>
          <label htmlFor="algo-select">Algorithm</label>
          <select
            id="algo-select"
            value={algorithm}
            onChange={(e) => setAlgorithm(e.target.value as ReduceAlgorithm)}
            disabled={!canReduce || busy}
            aria-describedby="algo-hint"
          >
            {ALGORITHMS.map((a) => (
              <option key={a.value} value={a.value}>
                {a.value}
              </option>
            ))}
          </select>
        </div>
        <button className="primary" onClick={() => onReduce(algorithm)} disabled={!canReduce || busy}>
          {busy ? "Reducing..." : "Reduce"}
        </button>
        <button className="ghost" onClick={onCancel} disabled={!busy}>
          Cancel reduction
        </button>
      </div>
      <p id="algo-hint" className="hint small">
        {hint}
      </p>
      {busy && (
        <p className="progress-note" role="status">
          <Glyph kind="run" />
          Every candidate is a full reset + run, so this can take minutes. Cancel stops new candidates; the best candidate
          confirmed so far is still reported.
        </p>
      )}
      {!canReduce && !result && <p className="hint">Run must reach COMPLETED before it can be reduced.</p>}

      {error && error.code === "ENVIRONMENT_MISMATCH" && <EnvironmentMismatch error={error} onRepin={onRepin} repinBusy={repinBusy} />}

      {error && error.code !== "ENVIRONMENT_MISMATCH" && (
        <div className="banner banner-error" role="alert">
          <strong>{error.code}</strong>
          <p>{error.message}</p>
          {error.correlation_id && <p className="small">correlation_id: {error.correlation_id}</p>}
        </div>
      )}

      {result && head && (
        <div role={result.stop_reason === "INFRA_ERROR" ? "alert" : undefined} className={`reduce-result r-${head.tone}${result.stop_reason === "INFRA_ERROR" ? " infra" : ""}`}>
          <h3 className="result-title">
            {result.stop_reason === "INFRA_ERROR" && <Glyph kind="infra" />}
            {head.title}
          </h3>
          <p className="detail-line">{explainStopReason(result.stop_reason)}</p>
          <p className="stop-code">
            <code>stop_reason: {result.stop_reason}</code>
          </p>
          <dl className="numbers">
            <div>
              <dt>Faults kept</dt>
              <dd>
                {keptCount}
                {totalFaults !== undefined && <span className="of"> of {totalFaults}</span>}
              </dd>
            </div>
            <div>
              <dt>Runs used</dt>
              <dd>
                {result.runs_used}
                {result.max_runs !== undefined && <span className="of"> of {result.max_runs}</span>}
              </dd>
            </div>
            <div>
              <dt>Confirmed</dt>
              <dd>{confirmed ? "Yes" : "No"}</dd>
            </div>
            {result.duration_ms !== undefined && result.duration_ms > 0 && (
              <div>
                <dt>Time</dt>
                <dd>{(result.duration_ms / 1000).toFixed(1)} s</dd>
              </div>
            )}
          </dl>
          <dl className="kv">
            <dt>Algorithm</dt>
            <dd>
              <code>{result.algorithm}</code>
            </dd>
            {result.max_runs !== undefined && (
              <>
                <dt>Budget</dt>
                <dd className="num">
                  {result.runs_used} of {result.max_runs} runs
                  {result.confirmation_runs !== undefined && ` (${result.confirmation_runs} confirmation)`}
                  {result.cache_hits ? `, ${result.cache_hits} cache hit(s)` : ""}
                  {result.skipped_invalid ? `, ${result.skipped_invalid} invalid candidate(s) skipped` : ""}
                </dd>
              </>
            )}
            <dt>{confirmed ? "Kept faults" : "accepted_intervention_ids (input set, NOT confirmed)"}</dt>
            <dd>
              {result.accepted_intervention_ids.length > 0 ? (
                <ul className="plain-list">
                  {result.accepted_intervention_ids.map((id) => (
                    <li key={id}>
                      <code>{id}</code>
                    </li>
                  ))}
                </ul>
              ) : (
                <span className="muted">(none)</span>
              )}
            </dd>
            <dt>1-minimal</dt>
            <dd>{oneMinimal ? "yes (not a proof of global minimum)" : "no: the search did not finish"}</dd>
            <dt>Stable</dt>
            <dd>{result.unstable ? "no: the outcome fluctuated under repeat confirmation" : "yes"}</dd>
            {result.state !== undefined && result.state !== "COMPLETED" && (
              <>
                <dt>State</dt>
                <dd>
                  <code>{result.state}</code>
                </dd>
              </>
            )}
          </dl>
          {result.error && <p className="small">{result.error}</p>}
          <p className="hint small">The controller reports totals only, not each trial, so no per-trial table is shown.</p>
        </div>
      )}
    </section>
  );
}
