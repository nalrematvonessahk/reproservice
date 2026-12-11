import { ArrowRight, ChevronRight, Play, Upload } from "lucide-react";
import { API_BASE } from "../api";
import { BUILTIN_EXAMPLES } from "../examples";
import type { Health } from "../health";
import { timeAgo } from "../history";
import type { HistoryEntry } from "../history";
import { EmptyState, KeptBar, OutcomeBadge } from "../components/Bits";

interface Props {
  history: HistoryEntry[];
  health: Health;
  onOpenRun: (e: HistoryEntry) => void;
  onLoad: (exampleKey?: string) => void;
  onAllRuns: () => void;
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

export default function Overview({ history, health, onOpenRun, onLoad, onAllRuns }: Props) {
  const s = stats(history);
  const latest = history.slice(0, 8);

  return (
    <div className="page">
      <div className="page-head">
        <h2 className="page-title">Overview</h2>
        <p className="lede">
          {history.length === 0
            ? "Reproduce a failure between services, shrink it to the faults that matter, and export the evidence."
            : `${history.length} run${history.length === 1 ? "" : "s"} started from this browser.`}
        </p>
      </div>

      {history.length === 0 ? (
        <div className="overview-empty">
          <EmptyState
            icon={<Play size={18} />}
            title="No runs yet"
            action={
              <button onClick={() => onLoad()}>
                <Upload size={14} aria-hidden />
                Load a scenario
              </button>
            }
          >
            Load a scenario and start a run. Runs started from this browser appear here.
          </EmptyState>
          <StartCard onLoad={onLoad} health={health} />
        </div>
      ) : (
        <>
          <dl className="kpis">
            <div className="kpi">
              <dt>Runs</dt>
              <dd>{history.length}</dd>
              <dd className="kpi-sub">{s.completed} completed</dd>
            </div>
            <div className="kpi">
              <dt>Original failure reproduced</dt>
              <dd className="t-breach">
                {s.reproduced} / {s.completed}
              </dd>
              <dd className="kpi-sub">of completed runs</dd>
            </div>
            <div className="kpi">
              <dt>Faults kept after reduction</dt>
              <dd className={s.reduced ? "t-fault" : ""}>{s.reduced ? `${s.kept} of ${s.faults}` : "—"}</dd>
              <dd className="kpi-sub">{s.reduced ? `${s.reduced} reduced run${s.reduced === 1 ? "" : "s"}` : "reduce a run to see this"}</dd>
            </div>
            <div className="kpi">
              <dt>Scenarios</dt>
              <dd>{s.scenarios}</dd>
              <dd className="kpi-sub">tried in this browser</dd>
            </div>
          </dl>

          <div className="overview-grid">
            <section className="card" aria-labelledby="latest-h">
              <div className="card-head">
                <h3 id="latest-h">Latest runs</h3>
                <button className="ghost small-btn" onClick={onAllRuns}>
                  View all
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
                              {e.kept_ids.length} of {e.active_ids.length} kept
                            </span>
                          </>
                        ) : (
                          <span>
                            {e.active_ids.length} of {e.faults_total} faults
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
          <h3 id="start-h">Start from an example</h3>
        </div>
        <ul className="example-list">
          {BUILTIN_EXAMPLES.map((ex) => (
            <li key={ex.key}>
              <button className="example-item" onClick={() => onLoad(ex.key)}>
                <span>
                  <strong>{ex.label}</strong>
                  <span className="d">{ex.description}</span>
                </span>
                <ArrowRight size={16} aria-hidden />
              </button>
            </li>
          ))}
        </ul>
      </section>
      <section className="card" aria-labelledby="stand-h">
        <div className="card-head">
          <h3 id="stand-h">Stand</h3>
          <span className={`health-badge h-${health}`}>
            <span className="stand-dot" aria-hidden="true" />
            {health === "up" ? "Reachable" : health === "down" ? "Unreachable" : "Checking"}
          </span>
        </div>
        <dl className="kv tight">
          <dt>Controller</dt>
          <dd>
            <code>{API_BASE}</code>
          </dd>
          <dt>Start it</dt>
          <dd>
            <code>docker compose -f deploy/docker-compose.yml up -d</code>
          </dd>
        </dl>
      </section>
    </div>
  );
}
