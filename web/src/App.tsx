import { useCallback, useEffect, useRef, useState } from "react";
import { FileCode, Upload } from "lucide-react";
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
import { OfflineBanner, PageBar, Sidebar, TabBar } from "./components/Shell";
import { EmptyState, outcomeWord } from "./components/Bits";
import CommandPalette from "./components/CommandPalette";
import Guide from "./components/Guide";
import { GUIDE_EXAMPLE_KEY, GUIDE_STEPS } from "./guide";
import type { CompareOutcome } from "./guide";
import { ToastHost, showToast } from "./toast";
import Overview from "./pages/Overview";
import Scenarios from "./pages/Scenarios";
import Runs from "./pages/Runs";
import { PATHS, useRoute } from "./router";
import { recordRun, useHistory } from "./history";
import type { HistoryEntry } from "./history";
import { useControllerHealth } from "./health";
import { runDurationSeconds } from "./verdict";
import { cancelRun, createRun, createScenario, describeError, getVersion, isExistingRun, reduceRun } from "./api";
import type { ErrorView } from "./api";
import { useEventPolling, useRunPolling } from "./hooks";
import { normalizeScenario } from "./scenario";
import { isTerminalState } from "./types";
import type { ReduceAlgorithm, ReduceResult, Run, Scenario } from "./types";
import { t, useLang } from "./i18n";

function newIdempotencyKey(): string {
  return `ui-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`;
}

type ErrLike = ErrorView;

export default function App() {
  useLang();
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
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [route, navigate] = useRoute();
  const { health, retry } = useControllerHealth();
  const history = useHistory();
  const [pendingExample, setPendingExample] = useState<string | undefined>(undefined);
  const [paletteOpen, setPaletteOpen] = useState(false);
  const [sheetOpen, setSheetOpen] = useState(false);
  // Guided demo: the open step, or null. The start counter remounts the loader, so a guide
  // always begins with the untouched example.
  const [guideIndex, setGuideIndex] = useState<number | null>(null);
  const [guideStarts, setGuideStarts] = useState(0);
  const [comparison, setComparison] = useState<CompareOutcome | null>(null);
  // Runs seen while still working: only those get a "finished" toast, so reopening an old
  // run from the history does not announce it again.
  const seenWorking = useRef<Set<string>>(new Set());
  const announced = useRef<Set<string>>(new Set());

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
    events.find((e) => e.event_id === selectedId) ??
    events.find((e) => e.result === "dropped" && !!e.action_id) ??
    events.find((e) => !!e.action_id && e.result !== "held") ??
    null;
  const acceptedIds = reduceResult && (reduceResult.confirmed ?? true) ? reduceResult.accepted_intervention_ids : null;
  const showDetail = currentStep <= 1;

  useEffect(() => {
    function onKey(e: KeyboardEvent) {
      if ((e.ctrlKey || e.metaKey) && !e.altKey && e.key.toLowerCase() === "k") {
        e.preventDefault();
        setPaletteOpen((open) => !open);
      }
    }
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, []);

  useEffect(() => {
    setSheetOpen(false);
  }, [runId, route]);

  useEffect(() => {
    setComparison(null);
  }, [runId]);

  useEffect(() => {
    if (!run) return;
    if (!isTerminalState(run.state)) {
      seenWorking.current.add(run.run_id);
    } else if (seenWorking.current.has(run.run_id) && !announced.current.has(run.run_id)) {
      announced.current.add(run.run_id);
      const word = outcomeWord(run.state, run.outcome);
      showToast(run.state === "INFRA_ERROR" ? "error" : "info", t("Run finished: {outcome}", { outcome: word }), run.run_id);
    }
  }, [run]);

  useEffect(() => {
    if (!run) return;
    const seconds = runDurationSeconds(run);
    recordRun({
      run_id: run.run_id,
      state: run.state,
      outcome: run.outcome,
      ...(isTerminalState(run.state) && seconds !== null ? { duration_ms: seconds * 1000 } : {}),
    });
  }, [run]);

  useEffect(() => {
    if (!runId || !reduceResult) return;
    recordRun({
      run_id: runId,
      reduction_runs: reduceResult.runs_used,
      ...((reduceResult.confirmed ?? true) ? { kept_ids: reduceResult.accepted_intervention_ids } : {}),
    });
  }, [runId, reduceResult]);

  function handleScenarioLoaded(sc: Scenario, vid: string) {
    setScenario(sc);
    setVersionId(vid);
    setActiveIds(new Set(sc.interventions.map((iv) => iv.id)));
    setRunId(null);
    setStep(0);
    setSelectedId(null);
    setStartError(null);
    setStartNotice(null);
    setReduceResult(null);
    setReduceError(null);
    navigate(PATHS.workbench);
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
    setSelectedId(null);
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
          t("This idempotency key was already used, so run {id} is shown instead of a new run.", { id: res.run_id }) +
            (sameVersion ? "" : " " + t("It belongs to a different scenario version ({old}), not the one loaded now ({now}).", { old: res.version_id, now: versionId })) +
            (same
              ? ""
              : " " + t("It was started with {n} intervention(s), not the {now} selected now.", { n: res.active_intervention_ids.length, now: requested.length })) +
            (sameVersion && same ? "" : " " + t("Use \"Start a different run\" for a new key."))
        );
      }
      setRunId(res.run_id);
      recordRun({
        run_id: res.run_id,
        version_id: versionId,
        scenario_id: scenario!.id,
        invariant_id: scenario!.invariant_id,
        state: isExistingRun(res) ? res.state : "VALIDATING",
        ...(isExistingRun(res) ? { outcome: res.outcome, active_ids: res.active_intervention_ids } : { active_ids: requested }),
        started_at: isExistingRun(res) ? res.created_at : new Date().toISOString(),
        faults_total: scenario!.interventions.length,
        scenario: scenario!,
      });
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
          message: t("The controller reports nothing to cancel yet. If the reduction is still running, try again."),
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
        const total = scenario ? scenario.interventions.length : res.accepted_intervention_ids.length;
        showToast(
          "success",
          (res.confirmed ?? true)
            ? t("Reduced to {kept} of {total} faults", { kept: res.accepted_intervention_ids.length, total })
            : t("Reduction finished without confirmation"),
          t("{n} run(s) · stop_reason {reason}", { n: res.runs_used, reason: res.stop_reason })
        );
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
    setSelectedId(null);
    setStartError(null);
    setStartNotice(null);
    setReduceResult(null);
    setReduceError(null);
    setIdempotencyKey(newIdempotencyKey());
  }

  function handleFullReset() {
    setStep(0);
    setSelectedId(null);
    setScenario(null);
    setVersionId(null);
    setActiveIds(new Set());
    setRunId(null);
    setStartError(null);
    setStartNotice(null);
    setReduceResult(null);
    setReduceError(null);
    setIdempotencyKey(newIdempotencyKey());
    navigate(PATHS.load);
  }

  function startGuide() {
    if (standHeld) return;
    setPendingExample(GUIDE_EXAMPLE_KEY);
    setGuideStarts((n) => n + 1);
    handleFullReset();
    setGuideIndex(0);
  }

  const goGuide = useCallback(
    (index: number) => {
      const next = GUIDE_STEPS[index];
      if (!next) return;
      setGuideIndex(index);
      if (next.view !== undefined) setStep(next.view);
      if (next.route !== route) navigate(PATHS[next.route]);
    },
    [navigate, route]
  );

  // Reopens a run from the local history: the run and its events are fetched again from the
  // controller by the polling hooks; only the scenario and version come from the record.
  function openRun(e: HistoryEntry) {
    if (standHeld) return;
    setScenario(e.scenario);
    setVersionId(e.version_id);
    setActiveIds(new Set(e.active_ids));
    setRunId(e.run_id);
    setStep(0);
    setSelectedId(null);
    setStartError(null);
    setStartNotice(null);
    setReduceResult(null);
    setReduceError(null);
    setIdempotencyKey(newIdempotencyKey());
    navigate(PATHS.workbench);
  }

  // A run from the controller's list that this browser has no record of: fetch the
  // scenario version it replays, then open it like a recorded run.
  async function openServerRun(r: Run) {
    if (standHeld) return;
    try {
      const v = await getVersion(r.version_id);
      openRun({
        run_id: r.run_id,
        version_id: r.version_id,
        scenario_id: r.scenario_id,
        invariant_id: v.scenario.invariant_id,
        state: r.state,
        outcome: r.outcome,
        started_at: r.created_at,
        faults_total: v.scenario.interventions.length,
        active_ids: r.active_intervention_ids,
        scenario: v.scenario,
      });
    } catch (e) {
      showToast("error", t("Could not open the run"), describeError(e).message);
    }
  }

  function openScenario(e: HistoryEntry) {
    if (standHeld) return;
    handleScenarioLoaded(e.scenario, e.version_id);
    setIdempotencyKey(newIdempotencyKey());
  }

  const selectEvent = useCallback((id: string) => {
    setSelectedId(id);
    setSheetOpen(true);
  }, []);
  const closeSheet = useCallback(() => setSheetOpen(false), []);

  const goLoad = useCallback(
    (exampleKey?: string) => {
      setPendingExample(exampleKey);
      navigate(PATHS.load);
    },
    [navigate]
  );

  const activeCount = run ? run.active_intervention_ids.length : activeIds.size;

  const workbench = route === "workbench" && scenario && versionId;
  const crumbs: Record<string, string[]> = {
    overview: [t("Overview")],
    scenarios: [t("Scenarios")],
    load: [t("Scenarios"), t("Load a scenario")],
    runs: [t("Runs")],
    workbench: [t("Run")],
    "not-found": [t("Not found")],
  };

  return (
    <div className="app">
      <a className="skip" href="#main">
        {t("Skip to content")}
      </a>
      <Sidebar route={route} health={health} scenarioId={scenario?.id ?? null} running={runActive} onSearch={() => setPaletteOpen(true)} onGuide={startGuide} guideDisabled={standHeld} />
      <div className="main-col">
        {workbench ? (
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
        ) : (
          <PageBar crumbs={crumbs[route]} sub={route === "load" || route === "workbench" ? (scenario ? t("current: {id}", { id: scenario.id }) : t("No scenario loaded")) : undefined} />
        )}
        {health === "down" && <OfflineBanner onRetry={retry} />}

        {workbench && <StepStrip step={currentStep} available={stepAvailable} onStep={setStep} />}

        <main id="main" tabIndex={-1} className={workbench ? `ws${showDetail ? "" : " no-detail"}` : "content"}>
          {route === "overview" && <Overview history={history} health={health} onOpenRun={openRun} onLoad={goLoad} onAllRuns={() => navigate(PATHS.runs)} onGuide={startGuide} guideDisabled={standHeld} />}
          {route === "scenarios" && <Scenarios history={history} onLoad={goLoad} onOpenScenario={openScenario} />}
          {route === "runs" && <Runs history={history} onOpenRun={openRun} onOpenServerRun={openServerRun} onLoad={() => goLoad()} />}
          {route === "load" && <ScenarioPanel key={`${pendingExample ?? "default"}-${guideStarts}`} initialKey={pendingExample} onLoaded={handleScenarioLoaded} disabled={standHeld} />}
          {route === "workbench" && !workbench && (
            <div className="page">
              <EmptyState
                icon={<FileCode size={18} />}
                title={t("No scenario loaded")}
                action={
                  <button onClick={() => goLoad()}>
                    <Upload size={14} aria-hidden />
                    {t("Load a scenario")}
                  </button>
                }
              >
                {t("Load a scenario to choose faults and start a run, or open a run from the Runs page.")}
              </EmptyState>
            </div>
          )}
          {route === "not-found" && (
            <div className="page">
              <EmptyState
                icon={<FileCode size={18} />}
                title={t("This page does not exist")}
                action={
                  <button onClick={() => navigate(PATHS.overview)}>{t("Go to overview")}</button>
                }
              >
                {t("The address may be mistyped, or the page belongs to a later version.")}
              </EmptyState>
            </div>
          )}

          {workbench && (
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

            <section className="pane center" aria-label={t("Workspace")}>
              {currentStep !== 0 && startError && <RunAlerts notice={null} error={startError} onRepin={handleRepin} repinBusy={repinning} />}
              <div hidden={currentStep !== 0}>
                <RunAlerts notice={startNotice} error={runError} onRepin={handleRepin} repinBusy={repinning} />
                <Headline
                  scenario={scenario}
                  run={run}
                  eventCount={events.length}
                  activeCount={activeCount}
                  locked={standHeld}
                  onRunAgain={handleRunAgain}
                />
                <TraceLanes
                  events={events}
                  interventions={scenario.interventions}
                  selectedId={selectedEvent?.event_id ?? null}
                  onSelect={selectEvent}
                  outcome={run?.state === "COMPLETED" ? run.outcome : undefined}
                  running={runActive}
                />
                <EventTimeline
                  events={events}
                  scenario={scenario}
                  selectedId={selectedEvent?.event_id ?? null}
                  onSelect={selectEvent}
                />
              </div>

              <div hidden={currentStep !== 1}>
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
                <TraceLanes
                  events={events}
                  interventions={scenario.interventions}
                  selectedId={selectedEvent?.event_id ?? null}
                  onSelect={selectEvent}
                  acceptedIds={acceptedIds}
                  outcome={run?.state === "COMPLETED" ? run.outcome : undefined}
                />
              </div>

              <div hidden={currentStep !== 2}>
                {run && run.state === "COMPLETED" && (
                  <ComparePanel
                    scenario={scenario}
                    versionId={versionId}
                    baselineRun={run}
                    reducedIds={reduceResult ? reduceResult.accepted_intervention_ids : null}
                    onBusyChange={setComparing}
                    onFinished={setComparison}
                    onRepin={handleRepin}
                    repinBusy={repinning}
                  />
                )}
              </div>

              <div hidden={currentStep !== 3}>
                {run && isTerminalState(run.state) && (
                  <ExportPanel key={run.run_id} run={run} scenario={scenario} reduction={reduceResult} />
                )}
              </div>
            </section>

            {showDetail && (
              <DetailPane
                event={selectedEvent}
                events={events}
                scenario={scenario}
                run={run}
                onSelect={setSelectedId}
                sheetOpen={sheetOpen}
                onCloseSheet={closeSheet}
              />
            )}
          </>
          )}
        </main>
        <footer className="foot">{t("SE-2416 diploma project · Astana IT University")}</footer>
      </div>
      <TabBar route={route} running={runActive} />
      {workbench && showDetail && sheetOpen && <div className="sheet-scrim" aria-hidden="true" onClick={closeSheet} />}
      <ToastHost />
      {guideIndex !== null && (
        <Guide
          index={guideIndex}
          context={{ scenario, run, reduction: reduceResult, reduceFailed: reduceError !== null, comparison }}
          visible={!paletteOpen}
          onIndex={goGuide}
          onClose={() => setGuideIndex(null)}
        />
      )}
      {paletteOpen && (
        <CommandPalette
          history={history}
          onNavigate={navigate}
          onLoadExample={(key) => goLoad(key)}
          onOpenRun={openRun}
          onGuide={startGuide}
          onClose={() => setPaletteOpen(false)}
        />
      )}
    </div>
  );
}
