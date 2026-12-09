import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { ApiError, cancelRun, createRun, describeError, waitForRun } from "../api";
import type { ErrorView } from "../api";
import EnvironmentMismatch from "./EnvironmentMismatch";
import type { Run, Scenario } from "../types";
import { MIN_REPEATS_FOR_CONCLUSION, runKey, summarizeRepeats } from "../compare";
import { badgeForRun, glyphForRun } from "./StatusBadge";
import Glyph from "./Glyph";
import { explainRun } from "../explain";
import { Trunc } from "./Value";

function tallyClass(r: Run): string {
  const kind = glyphForRun(r.state, r.outcome);
  return kind === "breach" ? "f" : kind === "pass" ? "p" : "o";
}

interface Props {
  scenario: Scenario;
  versionId: string;
  baselineRun: Run;
  reducedIds: string[] | null;
  // Lets the page keep navigation locked while repeats are in flight.
  onBusyChange?: (busy: boolean) => void;
  onRepin?: () => void;
  repinBusy?: boolean;
}

const REPEAT_OPTIONS = [1, MIN_REPEATS_FOR_CONCLUSION, 5];
// The controller releases the stand just after it writes COMPLETED (orchestrator.go
// runRegistered), so back-to-back repeats could in principle hit a 409 STAND_BUSY in that
// window. Retry that code, and only that one. (Not reproduced in manual testing.)
const BUSY_RETRIES = 10;
const BUSY_DELAY_MS = 300;

function sleep(ms: number) {
  return new Promise((r) => setTimeout(r, ms));
}

async function startRunWhenFree(body: Parameters<typeof createRun>[0]) {
  for (let i = 0; ; i++) {
    try {
      return await createRun(body);
    } catch (e) {
      if (!(e instanceof ApiError) || e.body.code !== "STAND_BUSY" || i >= BUSY_RETRIES) throw e;
      await sleep(BUSY_DELAY_MS);
    }
  }
}

function Environment({ scenario, versionId }: { scenario: Scenario; versionId: string }) {
  const digests = Object.entries(scenario.environment.image_digests ?? {});
  return (
    <dl className="kv compare-env">
      <dt>Version</dt>
      <dd>
        <Trunc value={versionId} max={28} />
      </dd>
      <dt>Seed</dt>
      <dd>
        <code>{scenario.environment.seed_id}</code>
        {scenario.environment.seed_hash ? (
          <span className="block">
            <Trunc value={scenario.environment.seed_hash} max={24} />
          </span>
        ) : null}
      </dd>
      <dt>Images</dt>
      <dd>
        {digests.length === 0 ? (
          <span className="muted">none pinned in this scenario</span>
        ) : (
          <ul className="plain-list digests">
            {digests.map(([svc, d]) => (
              <li key={svc}>
                <span className="svc">{svc}</span> <Trunc value={d} max={24} />
              </li>
            ))}
          </ul>
        )}
      </dd>
    </dl>
  );
}

// The controller has no dedicated "compare versions" endpoint and no notion of a fixed
// code version. A comparison is expressed with the existing primitives: re-run the same
// scenario version (same seed, same scenario) with a different active_intervention_ids
// set -- the reduced set, or an empty one to model "the fault is gone" -- repeat it, and
// show the outcomes next to the original run.
export default function ComparePanel({ scenario, versionId, baselineRun, reducedIds, onBusyChange, onRepin, repinBusy }: Props) {
  const [mode, setMode] = useState<"reduced" | "none" | "all">(reducedIds ? "reduced" : "none");
  const [repeats, setRepeats] = useState(MIN_REPEATS_FOR_CONCLUSION);
  const [runs, setRuns] = useState<Run[]>([]);
  const [running, setRunning] = useState(false);
  const [error, setError] = useState<ErrorView | null>(null);
  const currentRunId = useRef<string | null>(null);
  const cancelRequested = useRef(false);
  const alive = useRef(true);
  const abort = useRef(new AbortController());

  useEffect(() => {
    alive.current = true;
    abort.current = new AbortController(); // StrictMode re-runs effects after a cleanup
    return () => {
      alive.current = false;
      abort.current.abort(); // stop polling a run nobody is looking at any more
    };
  }, []);

  // Layout effect: the page must lock Reset/navigation before the next paint, not after.
  useLayoutEffect(() => {
    onBusyChange?.(running);
    return () => onBusyChange?.(false);
  }, [running, onBusyChange]);

  // Offer a reduction result when it appears; fall back when it goes away (a replayed
  // run clears it) so the select never shows one option while another would be sent.
  useEffect(() => {
    if (reducedIds) setMode("reduced");
    else setMode((m) => (m === "reduced" ? "none" : m));
  }, [reducedIds]);

  function idsForMode(): string[] {
    if (mode === "none") return [];
    if (mode === "reduced") return reducedIds ?? [];
    return scenario.interventions.map((iv) => iv.id);
  }

  async function handleRun() {
    setError(null);
    setRuns([]);
    cancelRequested.current = false;
    setRunning(true);
    const ids = idsForMode();
    const batch = Date.now();
    const ac = abort.current;
    try {
      for (let i = 0; i < repeats && !cancelRequested.current; i++) {
        const res = await startRunWhenFree({
          version_id: versionId,
          idempotency_key: `compare-${mode}-${batch}-${i}`,
          active_intervention_ids: ids,
        });
        currentRunId.current = res.run_id;
        // Cancel was clicked while this run was being started: it has no id to cancel yet.
        if (cancelRequested.current) await cancelRun(res.run_id).catch(() => undefined);
        const done = await waitForRun(res.run_id, { signal: ac.signal });
        currentRunId.current = null;
        if (!alive.current) return;
        setRuns((prev) => [...prev, done]);
        if (done.state !== "COMPLETED") break; // cancelled or infra error: do not keep repeating
      }
    } catch (e) {
      if (alive.current) setError(describeError(e));
    } finally {
      currentRunId.current = null;
      if (alive.current) setRunning(false);
    }
  }

  async function handleCancel() {
    cancelRequested.current = true; // also stops the loop between two repeats
    const id = currentRunId.current;
    if (!id) return;
    try {
      await cancelRun(id);
    } catch (e) {
      setError(describeError(e));
    }
  }

  const summary = summarizeRepeats(runs, baselineRun);
  const versionMismatch = runs.some((r) => r.version_id !== baselineRun.version_id);

  const order = ["ORIGINAL_FAILURE", "PASS"];
  const countKeys = Object.keys(summary.counts).sort((a, b) => {
    const ia = order.indexOf(a);
    const ib = order.indexOf(b);
    return (ia < 0 ? 9 : ia) - (ib < 0 ? 9 : ib) || a.localeCompare(b);
  });
  const conclusive = summary.verdict !== "none" && summary.verdict !== "insufficient";

  return (
    <section className="verify step-panel" aria-labelledby="verify-h">
      <div className="section-title">
        <h2 id="verify-h">Verify fix</h2>
      </div>
      <p className="lead">
        Re-runs the same scenario version (same seed and scenario) with a different active fault set, repeats it, and shows
        each result next to the original run. This models a fix by removing the fault; it does not test a different build
        of the service.
      </p>
      <div className="controls">
        <div>
          <label htmlFor="compare-mode">Candidate fault set</label>
          <select id="compare-mode" value={mode} onChange={(e) => setMode(e.target.value as typeof mode)} disabled={running}>
            <option value="none">None active (&quot;the fault is gone&quot;)</option>
            {reducedIds && <option value="reduced">Reduced set ({reducedIds.length})</option>}
            <option value="all">All faults (same as original)</option>
          </select>
        </div>
        <div>
          <label htmlFor="compare-repeats">Repetitions</label>
          <select id="compare-repeats" value={repeats} onChange={(e) => setRepeats(Number(e.target.value))} disabled={running}>
            {REPEAT_OPTIONS.map((n) => (
              <option key={n} value={n}>
                {n}
                {n < MIN_REPEATS_FOR_CONCLUSION ? " (no conclusion will be drawn)" : ""}
              </option>
            ))}
          </select>
        </div>
        <button className="primary" onClick={handleRun} disabled={running}>
          {running ? `Running ${runs.length + 1} of ${repeats}...` : "Run comparison"}
        </button>
        <button className="ghost" onClick={handleCancel} disabled={!running}>
          Cancel comparison
        </button>
      </div>

      {error && error.code === "ENVIRONMENT_MISMATCH" && <EnvironmentMismatch error={error} onRepin={onRepin} repinBusy={repinBusy} />}

      {error && error.code !== "ENVIRONMENT_MISMATCH" && (
        <div className={`banner ${error.code === "STAND_BUSY" ? "banner-warning" : "banner-error"}`} role="alert">
          <strong>{error.code}</strong>
          <p>{error.message}</p>
          {error.correlation_id && <p className="small">correlation_id: {error.correlation_id}</p>}
        </div>
      )}

      <div className="versions">
        <div className="version">
          <h3>Before: original run</h3>
          <div className="tally" role="list" aria-label="Result of the original run">
            <span role="listitem" className={tallyClass(baselineRun)} aria-label={`Original run: ${badgeForRun(baselineRun.state, baselineRun.outcome).text}`}>
              <Glyph kind={glyphForRun(baselineRun.state, baselineRun.outcome)} />
            </span>
          </div>
          <ul className="plain-list tally-counts">
            <li>
              <span className="num">1 of 1</span> <code>{runKey(baselineRun)}</code>
            </li>
          </ul>
          <p className="small muted">{baselineRun.active_intervention_ids.length} fault(s) active</p>
          <Environment scenario={scenario} versionId={baselineRun.version_id} />
        </div>
        <div className="version">
          <h3>After: candidate set</h3>
          {runs.length === 0 && !running && <p className="hint">Not run yet.</p>}
          {(runs.length > 0 || running) && (
            <>
              <div className="tally" role="list" aria-label="Result of each repeated run">
                {runs.map((r, i) => {
                  const badge = badgeForRun(r.state, r.outcome);
                  return (
                    <span key={r.run_id} role="listitem" className={tallyClass(r)} title={`#${i + 1}: ${badge.text}`} aria-label={`Run ${i + 1}: ${badge.text}`}>
                      <Glyph kind={glyphForRun(r.state, r.outcome)} />
                    </span>
                  );
                })}
                {running &&
                  Array.from({ length: Math.max(0, repeats - runs.length) }, (_, i) => (
                    <span key={`pending-${i}`} role="listitem" className={`pending${i === 0 ? " current" : ""}`} aria-label={`Run ${runs.length + i + 1}: ${i === 0 ? "running" : "waiting"}`}>
                      {i === 0 ? <Glyph kind="run" /> : null}
                    </span>
                  ))}
              </div>
              {runs.length > 0 && (
                <ul className="plain-list tally-counts">
                  {countKeys.map((k) => (
                    <li key={k}>
                      <span className="num">{summary.counts[k]} of {summary.total}</span> <code>{k}</code>
                    </li>
                  ))}
                </ul>
              )}
              {runs.length > 0 && (
                <p className="small muted">
                  {runs[0].active_intervention_ids.length} fault(s) active
                </p>
              )}
              {runs.length > 0 && <Environment scenario={scenario} versionId={runs[0].version_id} />}
              {runs.length === 1 && <p className="explain">{explainRun(runs[0].state, runs[0].outcome)}</p>}
            </>
          )}
        </div>
      </div>

      {versionMismatch && (
        <div className="banner banner-error" role="alert">
          <strong>Different scenario versions</strong>
          <p>The compared runs do not share a version_id, so this is not a like-for-like comparison.</p>
        </div>
      )}
      {!running && summary.text && (
        <div className={`conclusion${conclusive ? "" : " inconclusive"} c-${summary.verdict}`}>
          <h3>Result of the candidate set</h3>
          <p>{summary.text}</p>
        </div>
      )}
    </section>
  );
}
