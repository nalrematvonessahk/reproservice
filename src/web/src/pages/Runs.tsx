import { useState } from "react";
import { History, Trash2, Upload } from "lucide-react";
import { clearHistory, timeAgo } from "../history";
import type { HistoryEntry } from "../history";
import { badgeForRun } from "../components/StatusBadge";
import { EmptyState, KeptBar, OutcomeBadge } from "../components/Bits";
import ConfirmDialog from "../components/Dialog";
import { showToast } from "../toast";

interface Props {
  history: HistoryEntry[];
  onOpenRun: (e: HistoryEntry) => void;
  onLoad: () => void;
}

type Filter = "all" | "breach" | "pass" | "other" | "rest";

function bucket(e: HistoryEntry): Filter {
  const tone = badgeForRun(e.state, e.outcome).tone;
  if (tone === "tone-original-failure") return "breach";
  if (tone === "tone-pass") return "pass";
  if (tone === "tone-other-failure") return "other";
  return "rest";
}

const FILTERS: { key: Filter; label: string }[] = [
  { key: "all", label: "All" },
  { key: "breach", label: "Original failure" },
  { key: "pass", label: "Pass" },
  { key: "other", label: "Other failure" },
  { key: "rest", label: "Timeout, cancelled, infra" },
];

function duration(e: HistoryEntry) {
  if (e.duration_ms === undefined) return "";
  return e.duration_ms < 1000 ? `${Math.round(e.duration_ms)} ms` : `${(e.duration_ms / 1000).toFixed(1)} s`;
}

export default function Runs({ history, onOpenRun, onLoad }: Props) {
  const [filter, setFilter] = useState<Filter>("all");
  const [confirming, setConfirming] = useState(false);
  const counts = Object.fromEntries(FILTERS.map((f) => [f.key, f.key === "all" ? history.length : history.filter((e) => bucket(e) === f.key).length]));
  const visible = filter === "all" ? history : history.filter((e) => bucket(e) === filter);

  return (
    <div className="page">
      <div className="page-head with-action">
        <div>
          <h2 className="page-title">Runs</h2>
          <p className="lede">Runs started from this browser. The controller has no run list yet, so runs started elsewhere do not appear here.</p>
        </div>
        {history.length > 0 && (
          <button className="secondary" onClick={() => setConfirming(true)}>
            <Trash2 size={14} aria-hidden />
            Clear history
          </button>
        )}
      </div>

      {history.length === 0 ? (
        <EmptyState
          icon={<History size={18} />}
          title="No runs in this browser"
          action={
            <button onClick={onLoad}>
              <Upload size={14} aria-hidden />
              Load a scenario
            </button>
          }
        >
          Start a run and it is listed here, so you can open it again later.
        </EmptyState>
      ) : (
        <>
          <div className="segmented wrap" role="group" aria-label="Filter by outcome">
            {FILTERS.map((f) => (
              <button key={f.key} aria-pressed={filter === f.key} onClick={() => setFilter(f.key)}>
                {f.label} <span className="seg-n">{counts[f.key]}</span>
              </button>
            ))}
          </div>
          {visible.length === 0 ? (
            <p className="muted">No run has this outcome.</p>
          ) : (
            <div className="table-wrap">
              <table className="runs-table">
                <thead>
                  <tr>
                    <th scope="col">Run</th>
                    <th scope="col">Scenario</th>
                    <th scope="col">Outcome</th>
                    <th scope="col">Faults</th>
                    <th scope="col" className="num">
                      Duration
                    </th>
                    <th scope="col" className="num">
                      Started
                    </th>
                  </tr>
                </thead>
                <tbody>
                  {visible.map((e) => (
                    <tr key={e.run_id}>
                      <td>
                        <button className="link-cell" onClick={() => onOpenRun(e)} aria-label={`Open run ${e.run_id}`}>
                          <code>{e.run_id}</code>
                        </button>
                      </td>
                      <td>
                        <code className="cell-strong">{e.scenario_id}</code>
                        <span className="cell-sub">{e.invariant_id}</span>
                      </td>
                      <td>
                        <OutcomeBadge state={e.state} outcome={e.outcome} />
                      </td>
                      <td>
                        {e.kept_ids ? (
                          <span className="kept-cell">
                            <KeptBar kept={e.kept_ids.length} total={e.active_ids.length} />
                            {e.kept_ids.length} of {e.active_ids.length} kept
                          </span>
                        ) : (
                          `${e.active_ids.length} of ${e.faults_total} active`
                        )}
                      </td>
                      <td className="num">
                        <code>{duration(e)}</code>
                      </td>
                      <td className="num muted">{timeAgo(e.started_at)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </>
      )}

      {confirming && (
        <ConfirmDialog
          title="Clear the run history?"
          confirmLabel="Clear history"
          danger
          onClose={() => setConfirming(false)}
          onConfirm={() => {
            const count = history.length;
            clearHistory();
            showToast("success", "History cleared", `${count} run(s) removed from this browser. The controller keeps them.`);
            setConfirming(false);
          }}
        >
          This only forgets the list in this browser. Runs, events and reductions stay in the controller.
        </ConfirmDialog>
      )}
    </div>
  );
}
