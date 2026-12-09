import { useEffect, useRef } from "react";
import type { Run, Scenario } from "../types";
import { isTerminalState } from "../types";
import type { ReduceResult } from "../types";
import { actionLabel } from "../chain";
import { Trunc } from "./Value";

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
  // On a phone the pane sits above the results: once a run starts, fold it so the
  // verdict and the lanes come first. It stays open on wider screens.
  const details = useRef<HTMLDetailsElement>(null);
  const runId = run?.run_id ?? null;
  useEffect(() => {
    if (!runId || !details.current || typeof window.matchMedia !== "function") return;
    if (window.matchMedia("(max-width: 760px)").matches) details.current.open = false;
  }, [runId]);
  // The summary is not a control on wide screens, so the pane must never stay folded there.
  useEffect(() => {
    if (typeof window.matchMedia !== "function") return;
    const mq = window.matchMedia("(max-width: 760px)");
    const onChange = () => {
      if (!mq.matches && details.current) details.current.open = true;
    };
    mq.addEventListener?.("change", onChange);
    return () => mq.removeEventListener?.("change", onChange);
  }, []);
  const count = reduced ? `${keptIds.size} of ${total} ${proven ? "needed" : "kept"}` : `${activeIds.size} of ${total} applied`;

  return (
    <section className="pane faults-pane" aria-labelledby="faults-h">
      <details open ref={details}>
        <summary>
          <span className="pane-title">
            <h2 id="faults-h">Faults</h2>
            <span className="count">{count}</span>
          </span>
        </summary>
        <div className="faults-body">
          {reduced && (
            <p className="reduced-head">
              Reduced to <b>{keptIds.size} of {total}</b> faults in {reduced.runs_used} runs
            </p>
          )}
          <ul className={`faults${reduced ? " is-reduced" : ""}`}>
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
                    <code className="id" title={iv.id}>
                      {iv.id}
                    </code>
                    <span className="act">
                      <span className="mark">{actionLabel(iv)}</span>
                    </span>
                    <span className="sel">
                      <span className="route block">
                        {iv.selector.source} → {iv.selector.target}
                      </span>{" "}
                      <code>
                        {iv.selector.method} {iv.selector.normalized_path}
                      </code>
                      , attempt {iv.selector.attempt}
                    </span>
                    {iv.depends_on.length > 0 && <span className="sel">Waits for {iv.depends_on.join(", ")}</span>}
                    {state === "kept" && (
                      <span className="verdict-note">{proven ? "Needed: the failure stopped without it" : "Kept: not shown to be needed"}</span>
                    )}
                    {state === "cut" && <span className="verdict-note">Not needed: the failure reproduces without it</span>}
                  </label>
                </li>
              );
            })}
          </ul>

          <div className="start-block">
            <button className="primary wide" onClick={onStart} disabled={starting || isActive || locked || activeIds.size === 0}>
              {starting ? "Starting..." : "Start run"}
            </button>
            {activeIds.size === 0 && !isActive && <p className="hint small">Select at least one fault to start a run.</p>}
            <details className="key-details">
              <summary>Idempotency key</summary>
              <input
                id="idem-key"
                aria-label="Idempotency key"
                value={idempotencyKey}
                onChange={(e) => onIdempotencyKeyChange(e.target.value)}
                disabled={isActive}
                spellCheck={false}
              />
              <p className="hint small">Starting again with the same key shows the existing run instead of creating a new one.</p>
            </details>
          </div>

          <h3 className="sub">Scenario</h3>
          <dl className="facts">
            <dt>Id</dt>
            <dd>
              <Trunc value={scenario.id} max={26} />
            </dd>
            <dt>Operation</dt>
            <dd>{operations.join(", ") || "none"}</dd>
            <dt>Invariant</dt>
            <dd>
              <Trunc value={scenario.invariant_id} max={26} />
            </dd>
            <dt>Budget</dt>
            <dd className="num">
              {scenario.budget.runs} runs, {scenario.budget.seconds} s
            </dd>
            <dt>Profile</dt>
            <dd>
              <Trunc value={scenario.environment.compose_profile} max={26} />
            </dd>
            <dt>Seed</dt>
            <dd>
              <Trunc value={scenario.environment.seed_id} max={26} />
              {scenario.environment.seed_hash && (
                <span className="block">
                  <Trunc value={scenario.environment.seed_hash} max={20} />
                </span>
              )}
            </dd>
            {scenario.environment.checkout_timeout_ms !== undefined && (
              <>
                <dt>Timeout</dt>
                <dd className="num">{scenario.environment.checkout_timeout_ms} ms</dd>
              </>
            )}
            <dt>Images</dt>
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
