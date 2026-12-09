import { useEffect, useRef, useState } from "react";
import ScenarioPanel from "./components/ScenarioPanel";
import TopBar from "./components/TopBar";
import StepStrip from "./components/StepStrip";
import FaultsPane from "./components/FaultsPane";
import Headline from "./components/Headline";
import RunAlerts from "./components/RunAlerts";
import TraceLanes from "./components/TraceLanes";
import DetailPane from "./components/DetailPane";
import EventTimeline from "./components/EventTimeline";
import ReductionPanel from "./components/ReductionPanel";
import ComparePanel from "./components/ComparePanel";
import ExportPanel from "./components/ExportPanel";
import { API_BASE, cancelRun, createRun, createScenario, describeError, isExistingRun, reduceRun } from "./api";
import type { ErrorView } from "./api";
import { useEventPolling, useRunPolling } from "./hooks";
import { normalizeScenario } from "./scenario";
import { isTerminalState } from "./types";
import type { ReduceAlgorithm, ReduceResult, Scenario } from "./types";

function newIdempotencyKey(): string {
  return `ui-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`;
}

type ErrLike = ErrorView;

export default function App() {
  const [scenario, setScenario] = useState<Scenario | null>(null);
  const [versionId, setVersionId] = useState<string | null>(null);
  const [activeIds, setActiveIds] = useState<Set<string>>(new Set());
  const [idempotencyKey, setIdempotencyKey] = useState(newIdempotencyKey());

  const [runId, setRunId] = useState<string | null>(null);
  const [starting, setStarting] = useState(false);
  const [startError, setStartError] = useState<ErrLike | null>(null);
  const [startNotice, setStartNotice] = useState<string | null>(null);
  const { run, error: pollError } = useRunPolling(runId);
  const events = useEventPolling(runId, run?.state ?? null);

  const [reducing, setReducing] = useState(false);
  const [reduceResult, setReduceResult] = useState<ReduceResult | null>(null);
  const [reduceError, setReduceError] = useState<ErrLike | null>(null);
  const [comparing, setComparing] = useState(false);
  const [repinning, setRepinning] = useState(false);
  const [step, setStep] = useState(0);
  // undefined: nothing chosen yet, so the detail pane shows the first fault that fired;
  // null: the user cleared the selection with Escape.
  const [selectedId, setSelectedId] = useState<string | null | undefined>(undefined);
  const [hoveredId, setHoveredId] = useState<string | null>(null);

  const runError = startError ?? pollError;
  // The run the page currently shows; lets a slow reduce response detect that the user
  // has moved on to another run or scenario and drop its result instead of showing it there.
  const currentRunId = useRef<string | null>(null);
  currentRunId.current = runId;
  const runActive = run !== null && !isTerminalState(run.state);
  // Anything that holds the stand and is controlled from a panel that Reset or loading
  // another scenario would unmount: keep those controls locked until it ends.
  const standHeld = runActive || reducing || comparing;
  const terminal = run !== null && isTerminalState(run.state);
  const stepAvailable = [scenario !== null, terminal, run?.state === "COMPLETED", terminal];
  const currentStep = stepAvailable[step] ? step : 0;
  const selectedEvent =
    selectedId === null
      ? null
      : events.find((e) => e.event_id === selectedId) ??
        events.find((e) => e.result === "dropped" && !!e.action_id) ??
        events.find((e) => !!e.action_id && e.result !== "held") ??
        null;

  // Escape clears the selected event, unless focus is in a field that uses Escape itself.
  useEffect(() => {
    function onKey(e: KeyboardEvent) {
      if (e.key !== "Escape" || e.defaultPrevented) return;
      const t = e.target as HTMLElement | null;
      if (t && /^(INPUT|TEXTAREA|SELECT)$/.test(t.tagName)) return;
      setSelectedId(null);
      setHoveredId(null);
    }
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, []);
  const acceptedIds = reduceResult && (reduceResult.confirmed ?? true) ? reduceResult.accepted_intervention_ids : null;
  const showDetail = currentStep <= 1;

  function handleScenarioLoaded(sc: Scenario, vid: string) {
    setScenario(sc);
    setVersionId(vid);
    setActiveIds(new Set(sc.interventions.map((iv) => iv.id)));
    setRunId(null);
    setStep(0);
    setSelectedId(undefined);
    setStartError(null);
    setStartNotice(null);
    setReduceResult(null);
    setReduceError(null);
  }

  async function handleRepin() {
    if (!scenario) return;
    setRepinning(true);
    try {
      const res = await createScenario(scenario, { repin: true });
      const pinned = res.environment ? { ...scenario, environment: res.environment } : scenario;
      handleScenarioLoaded(normalizeScenario(pinned), res.version_id);
      setIdempotencyKey(newIdempotencyKey());
    } catch (e) {
      setStartError(describeError(e));
    } finally {
      setRepinning(false);
    }
  }

  function toggleIntervention(id: string) {
    setActiveIds((prev) => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  }

  async function handleStart(keyOverride?: string) {
    if (!versionId) return;
    setStep(0);
    setSelectedId(undefined);
    setStartError(null);
    setStartNotice(null);
    setReduceResult(null);
    setReduceError(null);
    setStarting(true);
    try {
      // Send ids in scenario order so the same selection always produces the same request.
      const requested = scenario!.interventions.map((iv) => iv.id).filter((id) => activeIds.has(id));
      const res = await createRun({
        version_id: versionId,
        idempotency_key: keyOverride ?? idempotencyKey,
        active_intervention_ids: requested,
      });
      if (isExistingRun(res)) {
        // 200 instead of 202: the key was already used, nothing new was started.
        const same = res.active_intervention_ids.join(",") === requested.join(",");
        const sameVersion = res.version_id === versionId;
        setStartNotice(
          `This idempotency key was already used, so run ${res.run_id} is shown instead of a new run.` +
            (sameVersion ? "" : ` It belongs to a different scenario version (${res.version_id}), not the one loaded now (${versionId}).`) +
            (same
              ? ""
              : ` It was started with ${res.active_intervention_ids.length} intervention(s), not the ${requested.length} selected now.`) +
            (sameVersion && same ? "" : ` Use "Start a different run" for a new key.`)
        );
      }
      setRunId(res.run_id);
    } catch (e) {
      setStartError(describeError(e));
    } finally {
      setStarting(false);
    }
  }

  async function handleCancel() {
    if (!runId) return;
    try {
      await cancelRun(runId);
    } catch {
      // the next poll tick will surface any real problem via pollError
    }
  }

  // Reductions have no polling that would surface a failed cancel, so report it here.
  async function handleCancelReduction() {
    if (!runId) return;
    try {
      const res = await cancelRun(runId);
      if (res.status === "not_running") {
        setReduceError({
          code: "CANCEL_NOT_APPLIED",
          message: "The controller reports nothing to cancel yet. If the reduction is still running, try again.",
          correlation_id: "",
        });
      }
    } catch (e) {
      setReduceError(describeError(e));
    }
  }

  async function handleReduce(algorithm: ReduceAlgorithm) {
    if (!runId) return;
    setReducing(true);
    setReduceError(null);
    const forRun = runId;
    try {
      const res = await reduceRun(forRun, algorithm);
      if (currentRunId.current === forRun) {
        setReduceResult(res);
        setReduceError(null);
      }
    } catch (e) {
      if (currentRunId.current === forRun) setReduceError(describeError(e));
    } finally {
      setReducing(false);
    }
  }

  function handleRunAgain() {
    const key = newIdempotencyKey();
    setIdempotencyKey(key);
    void handleStart(key);
  }

  function handleNewRun() {
    setRunId(null);
    setStep(0);
    setSelectedId(undefined);
    setStartError(null);
    setStartNotice(null);
    setReduceResult(null);
    setReduceError(null);
    setIdempotencyKey(newIdempotencyKey());
  }

  function handleFullReset() {
    setStep(0);
    setSelectedId(undefined);
    setScenario(null);
    setVersionId(null);
    setActiveIds(new Set());
    setRunId(null);
    setStartError(null);
    setStartNotice(null);
    setReduceResult(null);
    setReduceError(null);
    setIdempotencyKey(newIdempotencyKey());
  }

  const activeCount = run ? run.active_intervention_ids.length : activeIds.size;

  return (
    <div className="shell">
      <TopBar
        scenario={scenario}
        versionId={versionId}
        run={run}
        eventCount={events.length}
        locked={standHeld}
        onCancel={handleCancel}
        onNewRun={handleNewRun}
        onRunAgain={handleRunAgain}
      />

      {scenario && versionId && <StepStrip step={currentStep} available={stepAvailable} onStep={setStep} />}

      <main className={`ws${showDetail && scenario ? "" : " no-detail"}${scenario ? "" : " loader-ws"}`}>
        {!scenario && <ScenarioPanel onLoaded={handleScenarioLoaded} disabled={standHeld} />}

        {scenario && versionId && (
          <>
            <FaultsPane
              scenario={scenario}
              activeIds={activeIds}
              onToggleIntervention={toggleIntervention}
              idempotencyKey={idempotencyKey}
              onIdempotencyKeyChange={setIdempotencyKey}
              onStart={() => handleStart()}
              starting={starting}
              run={run}
              reduction={reduceResult}
              locked={standHeld && !runActive}
              onLoadAnother={handleFullReset}
            />

            <section className="pane center" aria-label="Workspace">
              {currentStep !== 0 && startError && <RunAlerts notice={null} error={startError} onRepin={handleRepin} repinBusy={repinning} />}
              <div hidden={currentStep !== 0} className="step-view">
                <RunAlerts notice={startNotice} error={runError} onRepin={handleRepin} repinBusy={repinning} />
                <Headline
                  scenario={scenario}
                  run={run}
                  eventCount={events.length}
                  activeCount={activeCount}
                  locked={standHeld}
                  onRunAgain={handleRunAgain}
                />
                {!(run?.state === "INFRA_ERROR" && events.length === 0) && (
                  <>
                    <TraceLanes
                      events={events}
                      interventions={scenario.interventions}
                      selectedId={selectedEvent?.event_id ?? null}
                      onSelect={setSelectedId}
                      hoveredId={hoveredId}
                      onHover={setHoveredId}
                      outcome={run?.state === "COMPLETED" ? run.outcome : undefined}
                      running={runActive}
                    />
                    <EventTimeline
                      events={events}
                      scenario={scenario}
                      selectedId={selectedEvent?.event_id ?? null}
                      onSelect={setSelectedId}
                      hoveredId={hoveredId}
                      onHover={setHoveredId}
                    />
                  </>
                )}
              </div>

              <div hidden={currentStep !== 1} className="step-view">
                <ReductionPanel
                  run={run}
                  onReduce={handleReduce}
                  onCancel={handleCancelReduction}
                  busy={reducing}
                  result={reduceResult}
                  totalFaults={scenario.interventions.length}
                  error={reduceError}
                  onRepin={handleRepin}
                  repinBusy={repinning}
                />
                {events.length > 0 && (
                  <h3 className="sub lanes-sub">{acceptedIds ? "Original run, faults the reduction removed are outlined" : "Original run"}</h3>
                )}
                <TraceLanes
                  events={events}
                  interventions={scenario.interventions}
                  selectedId={selectedEvent?.event_id ?? null}
                  onSelect={setSelectedId}
                  hoveredId={hoveredId}
                  onHover={setHoveredId}
                  acceptedIds={acceptedIds}
                  outcome={run?.state === "COMPLETED" ? run.outcome : undefined}
                />
              </div>

              <div hidden={currentStep !== 2} className="step-view">
                {run && run.state === "COMPLETED" && (
                  <ComparePanel
                    scenario={scenario}
                    versionId={versionId}
                    baselineRun={run}
                    reducedIds={reduceResult ? reduceResult.accepted_intervention_ids : null}
                    onBusyChange={setComparing}
                    onRepin={handleRepin}
                    repinBusy={repinning}
                  />
                )}
              </div>

              <div hidden={currentStep !== 3} className="step-view">
                {run && isTerminalState(run.state) && (
                  <ExportPanel key={run.run_id} run={run} scenario={scenario} reduction={reduceResult} />
                )}
              </div>
            </section>

            {showDetail && (
              <DetailPane event={selectedEvent} events={events} scenario={scenario} run={run} onSelect={setSelectedId} />
            )}
          </>
        )}
      </main>
      <footer>
        <aside className="notice" aria-label="Controller address">
          Controller <code>{API_BASE}</code>
        </aside>
        <span>SE-2416 diploma project</span>
      </footer>
    </div>
  );
}
