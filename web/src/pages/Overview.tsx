import { ArrowRight, ChevronRight, Compass, Play, Upload } from "lucide-react";
import { API_BASE } from "../api";
import { BUILTIN_EXAMPLES } from "../examples";
import type { Health } from "../health";
import { timeAgo } from "../history";
import type { HistoryEntry } from "../history";
import { EmptyState, KeptBar, OutcomeBadge } from "../components/Bits";
import { t, tn } from "../i18n";

interface Props {
  history: HistoryEntry[];
  health: Health;
  onOpenRun: (e: HistoryEntry) => void;
  onLoad: (exampleKey?: string) => void;
  onAllRuns: () => void;
  onGuide: () => void;
  guideDisabled: boolean;
}

function stats(history: HistoryEntry[]) {
  const completed = history.filter((e) => e.state === "COMPLETED");
  const reproduced = completed.filter((e) => e.outcome === "ORIGINAL_FAILURE").length;
  const reduced = history.filter((e) => e.kept_ids);
  const kept = reduced.reduce((n, e) => n + (e.kept_ids?.length ?? 0), 0);
  const faults = reduced.reduce((n, e) => n + e.active_ids.length, 0);
  const scenarios = new Set(history.map((e) => e.scenario_id)).size;
  return { completed: completed.length, reproduced, reduced: reduced.length, kept, faults, scenarios };
}

export default function Overview({ history, health, onOpenRun, onLoad, onAllRuns, onGuide, guideDisabled }: Props) {
  const s = stats(history);
  const latest = history.slice(0, 8);

  return (
    <div className="page">
      <div className="page-head">
        <div className="row">
          <h2 className="page-title">{t("Overview")}</h2>
          <div className="spacer" />
          <button className="secondary" onClick={onGuide} disabled={guideDisabled}>
            <Compass size={14} aria-hidden />
            {t("Start guided demo")}
          </button>
        </div>
        <p className="lede">
          {history.length === 0
            ? t("Reproduce a failure between services, shrink it to the faults that matter, and export the evidence.")
            : tn(history.length, "{n} run started from this browser.", "{n} runs started from this browser.")}
        </p>
      </div>

      {history.length === 0 ? (
        <div className="overview-empty">
          <EmptyState
            icon={<Play size={18} />}
            title={t("No runs yet")}
            action={
              <button onClick={() => onLoad()}>
                <Upload size={14} aria-hidden />
                {t("Load a scenario")}
              </button>
            }
          >
            {t("Load a scenario and start a run. Runs started from this browser appear here.")}
          </EmptyState>
          <StartCard onLoad={onLoad} health={health} />
        </div>
      ) : (
        <>
          <dl className="kpis">
            <div className="kpi">
              <dt>{t("Runs")}</dt>
              <dd>{history.length}</dd>
              <dd className="kpi-sub">{t("{n} completed", { n: s.completed })}</dd>
            </div>
            <div className="kpi">
              <dt>{t("Original failure reproduced")}</dt>
              <dd className="t-breach">
                {s.reproduced} / {s.completed}
              </dd>
              <dd className="kpi-sub">{t("of completed runs")}</dd>
            </div>
            <div className="kpi">
              <dt>{t("Faults kept after reduction")}</dt>
              <dd className={s.reduced ? "t-fault" : ""}>{s.reduced ? t("{n} of {total}", { n: s.kept, total: s.faults }) : "—"}</dd>
              <dd className="kpi-sub">{s.reduced ? tn(s.reduced, "{n} reduced run", "{n} reduced runs") : t("reduce a run to see this")}</dd>
            </div>
            <div className="kpi">
              <dt>{t("Scenarios")}</dt>
              <dd>{s.scenarios}</dd>
              <dd className="kpi-sub">{t("tried in this browser")}</dd>
            </div>
          </dl>

          <div className="overview-grid">
            <section className="card" aria-labelledby="latest-h">
              <div className="card-head">
                <h3 id="latest-h">{t("Latest runs")}</h3>
                <button className="ghost small-btn" onClick={onAllRuns}>
                  {t("View all")}
                  <ArrowRight size={14} aria-hidden />
                </button>
              </div>
              <ul className="run-list">
                {latest.map((e) => (
                  <li key={e.run_id}>
                    <button className="run-item" onClick={() => onOpenRun(e)}>
                      <span className="ri-main">
                        <code className="ri-id">{e.scenario_id}</code>
                        <span className="ri-inv">{e.invariant_id}</span>
                      </span>
                      <OutcomeBadge state={e.state} outcome={e.outcome} />
                      <span className="ri-kept">
                        {e.kept_ids ? (
                          <>
                            <KeptBar kept={e.kept_ids.length} total={e.active_ids.length} />
                            <span>
                              {t("{n} of {total} kept", { n: e.kept_ids.length, total: e.active_ids.length })}
                            </span>
                          </>
                        ) : (
                          <span>
                            {t("{n} of {total} faults", { n: e.active_ids.length, total: e.faults_total })}
                          </span>
                        )}
                      </span>
                      <span className="ri-when">{timeAgo(e.started_at)}</span>
                      <ChevronRight size={16} aria-hidden className="ri-chev" />
                    </button>
                  </li>
                ))}
              </ul>
            </section>
            <StartCard onLoad={onLoad} health={health} />
          </div>
        </>
      )}
    </div>
  );
}

function StartCard({ onLoad, health }: { onLoad: (k?: string) => void; health: Health }) {
  return (
    <div className="stack">
      <section className="card" aria-labelledby="start-h">
        <div className="card-head">
          <h3 id="start-h">{t("Start from an example")}</h3>
        </div>
        <ul className="example-list">
          {BUILTIN_EXAMPLES.map((ex) => (
            <li key={ex.key}>
              <button className="example-item" onClick={() => onLoad(ex.key)}>
                <span>
                  <strong>{ex.label}</strong>
                  <span className="d">{t(ex.description)}</span>
                </span>
                <ArrowRight size={16} aria-hidden />
              </button>
            </li>
          ))}
        </ul>
      </section>
      <section className="card" aria-labelledby="stand-h">
        <div className="card-head">
          <h3 id="stand-h">{t("Stand")}</h3>
          <span className={`health-badge h-${health}`}>
            <span className="stand-dot" aria-hidden="true" />
            {health === "up" ? t("Reachable") : health === "down" ? t("Unreachable") : t("Checking")}
          </span>
        </div>
        <dl className="kv tight">
          <dt>{t("Controller")}</dt>
          <dd>
            <code>{API_BASE}</code>
          </dd>
          <dt>{t("Start it")}</dt>
          <dd>
            <code>docker compose -f deploy/docker-compose.yml up -d</code>
          </dd>
        </dl>
      </section>
    </div>
  );
}
