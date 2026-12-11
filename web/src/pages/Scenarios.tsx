import { useMemo, useState } from "react";
import { ArrowRight, Plus, Search } from "lucide-react";
import { BUILTIN_EXAMPLES } from "../examples";
import { actionLabel } from "../chain";
import { normalizeScenario } from "../scenario";
import { timeAgo } from "../history";
import type { HistoryEntry } from "../history";
import type { Scenario } from "../types";
import { FaultChip, OutcomeBadge } from "../components/Bits";

interface Props {
  history: HistoryEntry[];
  onLoad: (exampleKey?: string) => void;
  onOpenScenario: (e: HistoryEntry) => void;
}

interface Row {
  key: string;
  source: "example" | "loaded";
  title: string;
  scenario: Scenario;
  description?: string;
  last?: HistoryEntry;
}

function rows(history: HistoryEntry[]): Row[] {
  const out: Row[] = BUILTIN_EXAMPLES.map((ex) => {
    const scenario = normalizeScenario(ex.scenario);
    return {
      key: `example-${ex.key}`,
      source: "example",
      title: ex.label,
      scenario,
      description: ex.description,
      last: history.find((h) => h.scenario_id === scenario.id),
    };
  });
  const seen = new Set(out.map((r) => r.scenario.id));
  for (const h of history) {
    if (seen.has(h.scenario_id)) continue;
    seen.add(h.scenario_id);
    out.push({ key: `loaded-${h.scenario_id}`, source: "loaded", title: h.scenario_id, scenario: h.scenario, last: h });
  }
  return out;
}

export default function Scenarios({ history, onLoad, onOpenScenario }: Props) {
  const [query, setQuery] = useState("");
  const [tab, setTab] = useState<"all" | "example" | "loaded">("all");
  const all = useMemo(() => rows(history), [history]);
  const q = query.trim().toLowerCase();
  const visible = all.filter(
    (r) =>
      (tab === "all" || r.source === tab) &&
      (!q || [r.title, r.scenario.id, r.scenario.invariant_id].some((v) => v.toLowerCase().includes(q)))
  );
  const counts = { all: all.length, example: all.filter((r) => r.source === "example").length, loaded: all.filter((r) => r.source === "loaded").length };

  return (
    <div className="page">
      <div className="page-head with-action">
        <div>
          <h2 className="page-title">Scenarios</h2>
          <p className="lede">Built-in examples and scenarios loaded in this browser. Each one names the faults to inject and the invariant to check.</p>
        </div>
        <button onClick={() => onLoad()}>
          <Plus size={14} aria-hidden />
          Load a scenario
        </button>
      </div>

      <div className="toolbar">
        <label className="search">
          <Search size={15} aria-hidden />
          <span className="sr-only">Filter scenarios</span>
          <input type="search" placeholder="Filter scenarios" value={query} onChange={(e) => setQuery(e.target.value)} />
        </label>
        <div className="segmented" role="group" aria-label="Scenario source">
          {(["all", "example", "loaded"] as const).map((t) => (
            <button key={t} aria-pressed={tab === t} onClick={() => setTab(t)}>
              {t === "all" ? "All" : t === "example" ? "Examples" : "Loaded"} <span className="seg-n">{counts[t]}</span>
            </button>
          ))}
        </div>
      </div>

      {visible.length === 0 ? (
        <p className="muted">No scenario matches this filter.</p>
      ) : (
        <ul className="scenario-grid">
          {visible.map((r) => (
            <li key={r.key} className="scenario-card">
              <div className="sc-top">
                <h3>{r.title}</h3>
                {r.source === "example" ? <span className="tag">example</span> : <span className="tag">loaded</span>}
              </div>
              <code className="sc-id">{r.scenario.id}</code>
              {r.description && <p className="sc-desc">{r.description}</p>}
              <div className="sc-faults">
                {r.scenario.interventions.slice(0, 3).map((iv) => (
                  <FaultChip key={iv.id}>{actionLabel(iv)}</FaultChip>
                ))}
                {r.scenario.interventions.length > 3 && <span className="muted small">+{r.scenario.interventions.length - 3}</span>}
              </div>
              <dl className="sc-meta">
                <div>
                  <dt>Invariant</dt>
                  <dd>
                    <code>{r.scenario.invariant_id}</code>
                  </dd>
                </div>
                <div>
                  <dt>Faults</dt>
                  <dd>{r.scenario.interventions.length}</dd>
                </div>
                <div>
                  <dt>Last run</dt>
                  <dd>{r.last ? <OutcomeBadge state={r.last.state} outcome={r.last.outcome} /> : <span className="muted">never</span>}</dd>
                </div>
              </dl>
              <div className="sc-foot">
                <span className="muted small">{r.last ? timeAgo(r.last.started_at) : " "}</span>
                {r.source === "example" ? (
                  <button className="secondary" onClick={() => onLoad(r.key.replace(/^example-/, ""))} aria-label={`Open ${r.title}`}>
                    Open
                    <ArrowRight size={14} aria-hidden />
                  </button>
                ) : (
                  <button className="secondary" onClick={() => r.last && onOpenScenario(r.last)} aria-label={`Open ${r.title}`}>
                    Open
                    <ArrowRight size={14} aria-hidden />
                  </button>
                )}
              </div>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
