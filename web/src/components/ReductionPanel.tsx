import { useState } from "react";
import type { ReduceAlgorithm, ReduceResult, Run } from "../types";
import { explainStopReason } from "../explain";
import type { ErrorView } from "../api";
import EnvironmentMismatch from "./EnvironmentMismatch";
import { t } from "../i18n";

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

export default function ReductionPanel({ run, onReduce, onCancel, busy, result, totalFaults, error, onRepin, repinBusy }: Props) {
  const [algorithm, setAlgorithm] = useState<ReduceAlgorithm>("ddmin");
  const canReduce = run !== null && run.state === "COMPLETED";
  // result.confirmed === false: even the full set was not confirmed, so the "accepted"
  // list is only the input, not a reduced result.
  const confirmed = result?.confirmed ?? true;
  const oneMinimal = result?.one_minimal ?? result?.stop_reason === "minimal";

  return (
    <section className="reduce" aria-labelledby="reduce-h">
      <div className="pane-title">
        <h2 id="reduce-h">{t("step|Reduce")}</h2>
      </div>
      <p className="muted small">
        {t("Finds a 1-minimal subset of the active interventions that still reproduces ORIGINAL_FAILURE under the same conditions. Not available until the run has reached a verdict.")}
      </p>
      <label htmlFor="algo-select">{t("Algorithm")}</label>
      <select
        id="algo-select"
        value={algorithm}
        onChange={(e) => setAlgorithm(e.target.value as ReduceAlgorithm)}
        disabled={!canReduce || busy}
      >
        <option value="ddmin">ddmin</option>
        <option value="sequential">sequential</option>
        <option value="dependency_aware">dependency_aware</option>
      </select>
      <div className="row">
        <button data-guide="reduce" onClick={() => onReduce(algorithm)} disabled={!canReduce || busy}>
          {busy ? t("Reducing...") : t("button|Reduce")}
        </button>
        <button className="secondary" onClick={onCancel} disabled={!busy}>
          {t("Cancel reduction")}
        </button>
      </div>
      {busy && (
        <p className="muted small" role="status">
          {t("Every candidate is a full reset + run, so this can take minutes. Cancel stops new candidates; the best candidate confirmed so far is still reported.")}
        </p>
      )}
      {!canReduce && !result && <p className="muted small">{t("Run must reach COMPLETED before it can be reduced.")}</p>}

      {error && error.code === "ENVIRONMENT_MISMATCH" && (
        <EnvironmentMismatch error={error} onRepin={onRepin} repinBusy={repinBusy} />
      )}

      {error && error.code !== "ENVIRONMENT_MISMATCH" && (
        <div className="banner banner-error" role="alert">
          <strong>{error.code}</strong>
          <p>{error.message}</p>
        </div>
      )}

      {result && (
        <div
          data-guide="reduced"
          role={result.stop_reason === "INFRA_ERROR" ? "alert" : undefined}
          className={`banner ${
            result.stop_reason === "INFRA_ERROR"
              ? "banner-error"
              : oneMinimal && !result.unstable
              ? "banner-success"
              : BUDGET_EXHAUSTED.has(result.stop_reason)
              ? "banner-warning"
              : "banner-neutral"
          }`}
        >
          <strong>stop_reason: {result.stop_reason}</strong>
          <p>{explainStopReason(result.stop_reason)}</p>
          <div className="minimal">
            <div>
              <span className="k">{t("Faults kept")}</span>
              <span className="v">
                {totalFaults !== undefined
                  ? t("{n} of {total}", { n: result.accepted_intervention_ids.length, total: totalFaults })
                  : result.accepted_intervention_ids.length}
              </span>
            </div>
            <div>
              <span className="k">{t("Runs used")}</span>
              <span className="v">
                {result.max_runs !== undefined ? t("{n} of {total}", { n: result.runs_used, total: result.max_runs }) : result.runs_used}
              </span>
            </div>
            <div>
              <span className="k">{t("Confirmed")}</span>
              <span className="v">{confirmed ? t("yes") : t("no")}</span>
            </div>
            {result.duration_ms !== undefined && result.duration_ms > 0 && (
              <div>
                <span className="k">{t("Time")}</span>
                <span className="v">{t("{s} s", { s: (result.duration_ms / 1000).toFixed(1) })}</span>
              </div>
            )}
          </div>
          <dl className="kv">
            <dt>{t("algorithm")}</dt>
            <dd>{result.algorithm}</dd>
            <dt>runs_used</dt>
            <dd>{result.runs_used}</dd>
            {result.max_runs !== undefined && (
              <>
                <dt>{t("budget")}</dt>
                <dd>
                  {t("{n} of {total} runs", { n: result.runs_used, total: result.max_runs })}
                  {result.confirmation_runs !== undefined && ` ${t("({n} confirmation)", { n: result.confirmation_runs })}`}
                  {result.cache_hits ? `, ${t("{n} cache hit(s)", { n: result.cache_hits })}` : ""}
                  {result.skipped_invalid ? `, ${t("{n} invalid candidate(s) skipped", { n: result.skipped_invalid })}` : ""}
                </dd>
              </>
            )}
            <dt>{confirmed ? "accepted_intervention_ids" : t("accepted_intervention_ids (input set, NOT confirmed)")}</dt>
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
                <span className="muted">{t("(none)")}</span>
              )}
            </dd>
            <dt>{t("1-minimal")}</dt>
            <dd>{oneMinimal ? t("yes (not a proof of global minimum)") : t("no -- the search did not finish")}</dd>
            <dt>{t("unstable")}</dt>
            <dd>{result.unstable ? t("yes -- fluctuated under repeat confirmation") : t("no")}</dd>
            {result.state !== undefined && result.state !== "COMPLETED" && (
              <>
                <dt>{t("state")}</dt>
                <dd>{result.state}</dd>
              </>
            )}

          </dl>
          {result.error && <p className="small">{result.error}</p>}
        </div>
      )}
    </section>
  );
}
