import type { Run, Scenario } from "../types";
import { isTerminalState } from "../types";
import type { ReduceResult } from "../types";
import { actionLabel } from "../chain";

interface Props {
  scenario: Scenario;
  activeIds: Set<string>;
  onToggleIntervention: (id: string) => void;
  idempotencyKey: string;
  onIdempotencyKeyChange: (v: string) => void;
  onStart: () => void;
  starting: boolean;
  run: Run | null;
  reduction: ReduceResult | null;
  locked: boolean;
  onLoadAnother: () => void;
}

export default function FaultsPane({
  scenario,
  activeIds,
  onToggleIntervention,
  idempotencyKey,
  onIdempotencyKeyChange,
  onStart,
  starting,
  run,
  reduction,
  locked,
  onLoadAnother,
}: Props) {
  const isActive = run !== null && !isTerminalState(run.state);
  const total = scenario.interventions.length;
  const reduced = reduction !== null && (reduction.confirmed ?? true) && reduction.accepted_intervention_ids.length > 0 ? reduction : null;
  const keptIds = new Set(reduced?.accepted_intervention_ids ?? []);
  const proven = reduced?.one_minimal === true && !reduced.unstable;
  const operations = Array.from(new Set(scenario.interventions.map((iv) => iv.selector.logical_operation)));
  const digests = Object.keys(scenario.environment.image_digests ?? {}).length;

  return (
    <section className="pane faults-pane" aria-labelledby="faults-h">
      <details open>
        <summary>
          <span className="pane-title">
            <h2 id="faults-h">Faults</h2>
            <span className="count">{reduced ? `${keptIds.size} of ${total} ${proven ? "needed" : "kept"}` : `${activeIds.size} of ${total} applied`}</span>
          </span>
        </summary>
        <div className="faults-body">
          {reduced && (
            <p className="reduced-head">
              Reduced to <b>{keptIds.size} of {total}</b> faults in {reduced.runs_used} runs
            </p>
          )}
          <ul className="faults">
            {scenario.interventions.map((iv) => {
              const state = reduced ? (keptIds.has(iv.id) ? "kept" : "cut") : "";
              return (
                <li key={iv.id} className={`fault ${state}`}>
                  <input
                    type="checkbox"
                    id={`fault-${iv.id}`}
                    checked={activeIds.has(iv.id)}
                    onChange={() => onToggleIntervention(iv.id)}
                    disabled={isActive || locked}
                  />
                  <label htmlFor={`fault-${iv.id}`}>
                    <code className="id">{iv.id}</code>
                    <span className="act">
                      <span className="mark">{actionLabel(iv)}</span>
                    </span>
                    <span className="sel">
                      {iv.selector.source} &rarr; {iv.selector.target} &middot; {iv.selector.method} {iv.selector.normalized_path} &middot; attempt {iv.selector.attempt}
                    </span>
                    {iv.depends_on.length > 0 && <span className="sel">depends_on: {iv.depends_on.join(", ")}</span>}
                    {state === "kept" && <span className="verdict-note">{proven ? "Needed: the failure stopped without it" : "Kept: not shown to be needed"}</span>}
                    {state === "cut" && <span className="verdict-note">Not needed: the failure reproduces without it</span>}
                  </label>
                </li>
              );
            })}
          </ul>

          <div className="start-block">
            <button onClick={onStart} disabled={starting || isActive || locked || activeIds.size === 0}>
              {starting ? "Starting..." : "Start run"}
            </button>
            <details className="key-details">
              <summary>Idempotency key</summary>
              <input
                id="idem-key"
                aria-label="Idempotency key"
                value={idempotencyKey}
                onChange={(e) => onIdempotencyKeyChange(e.target.value)}
                disabled={isActive}
              />
              <p className="muted small">
                Starting again with the same key shows the existing run instead of creating a new one.
              </p>
            </details>
          </div>

          <dl className="facts">
            <dt>scenario_id</dt>
            <dd>
              <code>{scenario.id}</code>
            </dd>
            <dt>Operation</dt>
            <dd>{operations.join(", ") || "none"}</dd>
            <dt>invariant_id</dt>
            <dd>
              <code>{scenario.invariant_id}</code>
            </dd>
            <dt>budget</dt>
            <dd>
              {scenario.budget.runs} runs / {scenario.budget.seconds}s
            </dd>
            <dt>compose_profile</dt>
            <dd>
              <code>{scenario.environment.compose_profile}</code>
            </dd>
            <dt>seed</dt>
            <dd>
              <code>{scenario.environment.seed_id}</code>
              {scenario.environment.seed_hash && (
                <>
                  {" "}
                  <code>{scenario.environment.seed_hash}</code>
                </>
              )}
            </dd>
            {scenario.environment.checkout_timeout_ms !== undefined && (
              <>
                <dt>checkout timeout</dt>
                <dd>{scenario.environment.checkout_timeout_ms} ms</dd>
              </>
            )}
            <dt>image digests</dt>
            <dd>{digests > 0 ? `${digests} pinned` : "none pinned"}</dd>
          </dl>
          <button className="linkish" onClick={onLoadAnother} disabled={locked}>
            Load another scenario
          </button>
        </div>
      </details>
    </section>
  );
}
