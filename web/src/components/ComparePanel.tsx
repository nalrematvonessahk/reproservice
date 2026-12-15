import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { ApiError, cancelRun, createRun, describeError, waitForRun } from "../api";
import type { ErrorView } from "../api";
import EnvironmentMismatch from "./EnvironmentMismatch";
import type { Run, Scenario } from "../types";
import { MIN_REPEATS_FOR_CONCLUSION, summarizeRepeats } from "../compare";
import StatusBadge, { badgeForRun, glyphForRun } from "./StatusBadge";
import Glyph from "./Glyph";
import { explainRun } from "../explain";
import type { CompareOutcome } from "../guide";
import { t } from "../i18n";

interface Props {
  scenario: Scenario;
  versionId: string;
  baselineRun: Run;
  reducedIds: string[] | null;
  // Lets the page keep navigation locked while repeats are in flight.
  onBusyChange?: (busy: boolean) => void;
  // Reports the runs of a comparison once it has ended, however it ended.
  onFinished?: (outcome: CompareOutcome) => void;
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
      <dt>version_id</dt>
      <dd>
        <code>{versionId}</code>
      </dd>
      <dt>{t("seed")}</dt>
      <dd>
        <code>{scenario.environment.seed_id}</code>
        {scenario.environment.seed_hash ? ` ${t("(hash {hash})", { hash: scenario.environment.seed_hash })}` : ""}
      </dd>
      <dt>{t("image digests")}</dt>
      <dd>
        {digests.length === 0 ? (
          <span className="muted">{t("none pinned in this scenario")}</span>
        ) : (
          digests.map(([svc, d]) => (
            <div key={svc}>
              {svc}: <code>{d}</code>
            </div>
          ))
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
export default function ComparePanel({ scenario, versionId, baselineRun, reducedIds, onBusyChange, onFinished, onRepin, repinBusy }: Props) {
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
    const finished: Run[] = [];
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
        finished.push(done);
        setRuns((prev) => [...prev, done]);
        if (done.state !== "COMPLETED") break; // cancelled or infra error: do not keep repeating
      }
    } catch (e) {
      if (alive.current) setError(describeError(e));
    } finally {
      currentRunId.current = null;
      if (alive.current) {
        setRunning(false);
        onFinished?.({ activeIds: ids, runs: finished });
      }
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

  return (
    <section className="verify" aria-labelledby="verify-h">
      <div className="pane-title">
        <h2 id="verify-h">{t("Verify fix")}</h2>
      </div>
      <p className="muted small">
        {t("Re-runs the same scenario version (same seed and scenario) with a different active intervention set, repeats it, and shows each result next to the original run. This models a fix by removing the fault; it does not test a different build of the service.")}
      </p>
      <label htmlFor="compare-mode">{t("Candidate intervention set")}</label>
      <select
        id="compare-mode"
        data-guide="verify"
        value={mode}
        onChange={(e) => setMode(e.target.value as typeof mode)}
        disabled={running}
      >
        <option value="none">{t("None active (\"the fault is gone\")")}</option>
        {reducedIds && <option value="reduced">{t("Reduced set ({n})", { n: reducedIds.length })}</option>}
        <option value="all">{t("All interventions (same as original)")}</option>
      </select>
      <label htmlFor="compare-repeats">{t("Repetitions")}</label>
      <select
        id="compare-repeats"
        value={repeats}
        onChange={(e) => setRepeats(Number(e.target.value))}
        disabled={running}
      >
        {REPEAT_OPTIONS.map((n) => (
          <option key={n} value={n}>
            {n}
            {n < MIN_REPEATS_FOR_CONCLUSION ? ` ${t("(no conclusion will be drawn)")}` : ""}
          </option>
        ))}
      </select>
      <div className="row">
        <button data-guide="verify" onClick={handleRun} disabled={running}>
          {running ? t("Running {n} of {total}...", { n: runs.length + 1, total: repeats }) : t("Run comparison")}
        </button>
        <button className="secondary" onClick={handleCancel} disabled={!running}>
          {t("Cancel comparison")}
        </button>
      </div>

      {error && error.code === "ENVIRONMENT_MISMATCH" && (
        <EnvironmentMismatch error={error} onRepin={onRepin} repinBusy={repinBusy} />
      )}

      {error && error.code !== "ENVIRONMENT_MISMATCH" && (
        <div className={`banner ${error.code === "STAND_BUSY" ? "banner-warning" : "banner-error"}`} role="alert">
          <strong>{error.code}</strong>
          <p>{error.message}</p>
          {error.correlation_id && <p className="small muted">correlation_id: {error.correlation_id}</p>}
        </div>
      )}

      <div className="versions" data-guide="compared">
        <div className="version">
          <h3>{t("Before: original run")}</h3>
          <StatusBadge state={baselineRun.state} outcome={baselineRun.outcome} />
          <p className="small muted">{t("{n} intervention(s) active, 1 run", { n: baselineRun.active_intervention_ids.length })}</p>
          <Environment scenario={scenario} versionId={baselineRun.version_id} />
        </div>
        <div className="version">
          <h3>{t("After: candidate set")}</h3>
          {runs.length === 0 ? (
            <p className="muted small">{running ? t("Waiting for the first result...") : t("Not run yet.")}</p>
          ) : (
            <>
              <div className="tally" role="list" aria-label={t("Result of each repeated run")}>
                {runs.map((r, i) => {
                  const badge = badgeForRun(r.state, r.outcome);
                  const kind = glyphForRun(r.state, r.outcome);
                  const cls = kind === "breach" ? "f" : kind === "pass" ? "p" : "o";
                  return (
                    <span key={r.run_id} role="listitem" className={cls} title={`#${i + 1}: ${badge.text}`} aria-label={t("Run {n}: {outcome}", { n: i + 1, outcome: badge.text })}>
                      <Glyph kind={kind} />
                    </span>
                  );
                })}
              </div>
              <ul className="plain-list counts">
                {runs.map((r, i) => (
                  <li key={r.run_id}>
                    #{i + 1} <StatusBadge state={r.state} outcome={r.outcome} />
                  </li>
                ))}
              </ul>
              <p className="small muted">{t("{n} intervention(s) active", { n: runs[0].active_intervention_ids.length })}</p>
              <Environment scenario={scenario} versionId={runs[0].version_id} />
              {runs.length === 1 && <p className="explain">{explainRun(runs[0].state, runs[0].outcome)}</p>}
            </>
          )}
        </div>
      </div>

      {versionMismatch && (
        <div className="banner banner-error" role="alert">
          <strong>{t("Different scenario versions")}</strong>
          <p>{t("The compared runs do not share a version_id, so this is not a like-for-like comparison.")}</p>
        </div>
      )}
      {!running && summary.text && (
        <div className={`banner ${summary.verdict === "no_failure_observed" ? "banner-success" : "banner-neutral"}`}>
          <strong>{t("Result of the candidate set")}</strong>
          <p>{summary.text}</p>
        </div>
      )}
    </section>
  );
}
