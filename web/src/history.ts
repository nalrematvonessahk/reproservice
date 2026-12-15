import { useEffect, useState } from "react";
import type { Outcome, RunState, Scenario } from "./types";
import { getLang, t } from "./i18n";

// Runs started from this browser. Overview and the command palette read this local
// record, and the Runs page uses it to add what only the browser knows (invariant, offered
// faults, reduction result) to the controller's run list. It is a convenience, not evidence:
// the run itself is always fetched from the controller when it is opened.
export interface HistoryEntry {
  run_id: string;
  version_id: string;
  scenario_id: string;
  invariant_id: string;
  state: RunState;
  outcome?: Outcome;
  started_at: string;
  duration_ms?: number;
  faults_total: number;
  active_ids: string[];
  kept_ids?: string[];
  reduction_runs?: number;
  scenario: Scenario;
}

const KEY = "reproservice.history.v1";
const LIMIT = 200;
const EVENT = "reproservice-history";

function storage(): Storage | null {
  try {
    return typeof window !== "undefined" ? window.localStorage : null;
  } catch {
    return null;
  }
}

export function readHistory(): HistoryEntry[] {
  const raw = storage()?.getItem(KEY);
  if (!raw) return [];
  try {
    const parsed = JSON.parse(raw);
    return Array.isArray(parsed) ? (parsed as HistoryEntry[]).filter((e) => e && typeof e.run_id === "string") : [];
  } catch {
    return [];
  }
}

function write(entries: HistoryEntry[]) {
  const s = storage();
  if (!s) return;
  try {
    s.setItem(KEY, JSON.stringify(entries.slice(0, LIMIT)));
  } catch {
    // quota or private mode: history is optional, the run view still works
  }
  window.dispatchEvent(new Event(EVENT));
}

// Inserts a new entry at the top or merges fields into an existing one.
export function recordRun(entry: Partial<HistoryEntry> & { run_id: string }) {
  const all = readHistory();
  const i = all.findIndex((e) => e.run_id === entry.run_id);
  if (i >= 0) {
    const merged = { ...all[i], ...entry };
    if (JSON.stringify(merged) === JSON.stringify(all[i])) return;
    all[i] = merged;
    write(all);
  } else if (entry.scenario && entry.version_id) {
    write([entry as HistoryEntry, ...all]);
  }
}

export function clearHistory() {
  write([]);
}

export function useHistory(): HistoryEntry[] {
  const [entries, setEntries] = useState<HistoryEntry[]>(readHistory);
  useEffect(() => {
    const update = () => setEntries(readHistory());
    window.addEventListener(EVENT, update);
    window.addEventListener("storage", update);
    return () => {
      window.removeEventListener(EVENT, update);
      window.removeEventListener("storage", update);
    };
  }, []);
  return entries;
}

export function timeAgo(iso: string, now = Date.now()): string {
  const at = Date.parse(iso);
  if (Number.isNaN(at)) return "";
  const s = Math.max(0, Math.round((now - at) / 1000));
  if (s < 60) return t("just now");
  const m = Math.round(s / 60);
  if (m < 60) return t("{n} min ago", { n: m });
  const h = Math.round(m / 60);
  if (h < 24) return t("{n} h ago", { n: h });
  return new Date(at).toLocaleDateString({ en: "en-GB", ru: "ru-RU", kk: "kk-KZ" }[getLang()], { day: "numeric", month: "short" });
}
