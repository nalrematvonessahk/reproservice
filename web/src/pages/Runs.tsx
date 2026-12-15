import { useEffect, useMemo, useState } from "react";
import { History, Trash2, Upload } from "lucide-react";
import { clearHistory, timeAgo } from "../history";
import type { HistoryEntry } from "../history";
import { describeError, listRuns } from "../api";
import type { ListRunsResponse } from "../api";
import type { Outcome, Run, RunState } from "../types";
import { isTerminalState } from "../types";
import { badgeForRun } from "../components/StatusBadge";
import { EmptyState, KeptBar, OutcomeBadge } from "../components/Bits";
import ConfirmDialog from "../components/Dialog";
import { showToast } from "../toast";
import { msg, t } from "../i18n";

interface Props {
  history: HistoryEntry[];
  onOpenRun: (e: HistoryEntry) => void;
  // Opens a run this browser has no record of; the caller fetches its scenario version.
  onOpenServerRun?: (r: Run) => void;
  onLoad: () => void;
  // The controller's run list; replaced in tests.
  loadPage?: (after?: string) => Promise<ListRunsResponse>;
}

type Filter = "all" | "breach" | "pass" | "other" | "rest";

// One table row: the controller's run, plus what this browser recorded about it
// (invariant, faults offered, reduction result), when it has a record.
interface Row {
  run_id: string;
  scenario_id: string;
  invariant_id?: string;
  state: RunState;
  outcome?: Outcome;
  active: number;
  faults_total?: number;
  kept?: number;
  duration_ms?: number;
  started_at: string;
  local?: HistoryEntry;
  server?: Run;
}

function fromHistory(e: HistoryEntry): Row {
  return {
    run_id: e.run_id,
    scenario_id: e.scenario_id,
    invariant_id: e.invariant_id,
    state: e.state,
    outcome: e.outcome,
    active: e.active_ids.length,
    faults_total: e.faults_total,
    kept: e.kept_ids?.length,
    duration_ms: e.duration_ms,
    started_at: e.started_at,
    local: e,
  };
}

function fromServer(r: Run, local?: HistoryEntry): Row {
  const elapsed = Date.parse(r.updated_at) - Date.parse(r.created_at);
  return {
    run_id: r.run_id,
    scenario_id: r.scenario_id,
    invariant_id: local?.invariant_id,
    state: r.state,
    outcome: r.outcome,
    active: r.active_intervention_ids.length,
    faults_total: local?.faults_total,
    kept: local?.kept_ids?.length,
    duration_ms: local?.duration_ms ?? (isTerminalState(r.state) && elapsed >= 0 ? elapsed : undefined),
    started_at: r.created_at,
    local,
    server: r,
  };
}

function bucket(r: Row): Filter {
  const tone = badgeForRun(r.state, r.outcome).tone;
  if (tone === "tone-original-failure") return "breach";
  if (tone === "tone-pass") return "pass";
  if (tone === "tone-other-failure") return "other";
  return "rest";
}

const FILTERS: { key: Filter; label: string }[] = [
  { key: "all", label: msg("All") },
  { key: "breach", label: msg("Original failure") },
  { key: "pass", label: msg("Pass") },
  { key: "other", label: msg("Other failure") },
  { key: "rest", label: msg("Timeout, cancelled, infra") },
];

function duration(r: Row) {
  if (r.duration_ms === undefined) return "";
  return r.duration_ms < 1000 ? t("{n} ms", { n: Math.round(r.duration_ms) }) : t("{s} s", { s: (r.duration_ms / 1000).toFixed(1) });
}

function faults(r: Row) {
  if (r.kept !== undefined) {
    return (
      <span className="kept-cell">
        <KeptBar kept={r.kept} total={r.active} />
        {t("{n} of {total} kept", { n: r.kept, total: r.active })}
      </span>
    );
  }
  return r.faults_total !== undefined ? t("{n} of {total} active", { n: r.active, total: r.faults_total }) : t("{n} active", { n: r.active });
}

type Source = { kind: "loading" } | { kind: "controller"; runs: Run[]; next: string } | { kind: "browser"; reason: string };

const defaultLoad = (after?: string) => listRuns({ after });

export default function Runs({ history, onOpenRun, onOpenServerRun, onLoad, loadPage = defaultLoad }: Props) {
  const [filter, setFilter] = useState<Filter>("all");
  const [confirming, setConfirming] = useState(false);
  const [source, setSource] = useState<Source>({ kind: "loading" });
  const [loadingMore, setLoadingMore] = useState(false);

  useEffect(() => {
    let live = true;
    loadPage()
      .then((p) => live && setSource({ kind: "controller", runs: p.runs, next: p.next_cursor }))
      .catch((e) => live && setSource({ kind: "browser", reason: describeError(e).message }));
    return () => {
      live = false;
    };
  }, [loadPage]);

  async function loadMore() {
    if (source.kind !== "controller" || !source.next) return;
    setLoadingMore(true);
    try {
      const p = await loadPage(source.next);
      setSource({ kind: "controller", runs: [...source.runs, ...p.runs], next: p.next_cursor });
    } catch (e) {
      showToast("error", t("Could not load more runs"), describeError(e).message);
    } finally {
      setLoadingMore(false);
    }
  }

  const rows = useMemo(() => {
    if (source.kind !== "controller") return history.map(fromHistory);
    const byId = new Map(history.map((e) => [e.run_id, e]));
    return source.runs.map((r) => fromServer(r, byId.get(r.run_id)));
  }, [source, history]);

  const counts = Object.fromEntries(FILTERS.map((f) => [f.key, f.key === "all" ? rows.length : rows.filter((r) => bucket(r) === f.key).length]));
  const visible = filter === "all" ? rows : rows.filter((r) => bucket(r) === filter);
  const fromController = source.kind === "controller";

  function open(r: Row) {
    if (r.local) onOpenRun(r.local);
    else if (r.server && onOpenServerRun) onOpenServerRun(r.server);
  }

  return (
    <div className="page">
      <div className="page-head with-action">
        <div>
          <h2 className="page-title">{t("Runs")}</h2>
          {source.kind === "browser" ? (
            <p className="lede" role="status">
              {t("The controller's run list is unavailable ({reason}), so this shows the runs started from this browser.", { reason: source.reason })}
            </p>
          ) : (
            <p className="lede">{t("Runs on this controller, newest first. Candidate runs of a reduction are not listed; filters count the runs loaded so far.")}</p>
          )}
        </div>
        {history.length > 0 && (
          <button className="secondary" onClick={() => setConfirming(true)}>
            <Trash2 size={14} aria-hidden />
            {t("Clear history")}
          </button>
        )}
      </div>

      {source.kind === "loading" && rows.length === 0 ? (
        <p className="muted" role="status">
          {t("Loading runs…")}
        </p>
      ) : rows.length === 0 ? (
        <EmptyState
          icon={<History size={18} />}
          title={fromController ? t("No runs on this controller") : t("No runs in this browser")}
          action={
            <button onClick={onLoad}>
              <Upload size={14} aria-hidden />
              {t("Load a scenario")}
            </button>
          }
        >
          {t("Start a run and it is listed here, so you can open it again later.")}
        </EmptyState>
      ) : (
        <>
          <div className="segmented wrap" role="group" aria-label={t("Filter by outcome")}>
            {FILTERS.map((f) => (
              <button key={f.key} aria-pressed={filter === f.key} onClick={() => setFilter(f.key)}>
                {t(f.label)} <span className="seg-n">{counts[f.key]}</span>
              </button>
            ))}
          </div>
          {visible.length === 0 ? (
            <p className="muted">{t("No loaded run has this outcome.")}</p>
          ) : (
            <div className="table-wrap">
              <table className="runs-table">
                <thead>
                  <tr>
                    <th scope="col">{t("Run")}</th>
                    <th scope="col">{t("Scenario")}</th>
                    <th scope="col">{t("Outcome")}</th>
                    <th scope="col">{t("Faults")}</th>
                    <th scope="col" className="num">
                      {t("Duration")}
                    </th>
                    <th scope="col" className="num">
                      {t("Started")}
                    </th>
                  </tr>
                </thead>
                <tbody>
                  {visible.map((r) => (
                    <tr key={r.run_id}>
                      <td>
                        <button className="link-cell" onClick={() => open(r)} aria-label={t("Open run {id}", { id: r.run_id })}>
                          <code>{r.run_id}</code>
                        </button>
                      </td>
                      <td>
                        <code className="cell-strong">{r.scenario_id}</code>
                        {r.invariant_id && <span className="cell-sub">{r.invariant_id}</span>}
                      </td>
                      <td>
                        <OutcomeBadge state={r.state} outcome={r.outcome} />
                      </td>
                      <td className="nowrap">{faults(r)}</td>
                      <td className="num">
                        <code>{duration(r)}</code>
                      </td>
                      <td className="num muted">{timeAgo(r.started_at)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
          {source.kind === "controller" && source.next && (
            <button className="secondary load-more" onClick={loadMore} disabled={loadingMore}>
              {loadingMore ? t("Loading…") : t("Load more runs")}
            </button>
          )}
        </>
      )}

      {confirming && (
        <ConfirmDialog
          title={t("Clear the run history?")}
          confirmLabel={t("Clear history")}
          danger
          onClose={() => setConfirming(false)}
          onConfirm={() => {
            const count = history.length;
            clearHistory();
            showToast("success", t("History cleared"), t("{n} run(s) removed from this browser. The controller keeps them.", { n: count }));
            setConfirming(false);
          }}
        >
          {t("This only forgets what this browser recorded about runs: invariants, offered faults and reduction results. Runs, events and reductions stay in the controller.")}
        </ConfirmDialog>
      )}
    </div>
  );
}
