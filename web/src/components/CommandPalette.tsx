import { useEffect, useMemo, useRef, useState } from "react";
import type { KeyboardEvent, ReactNode } from "react";
import { Compass, FileCode, History, LayoutDashboard, Play, Search, Upload } from "lucide-react";
import { BUILTIN_EXAMPLES } from "../examples";
import type { HistoryEntry } from "../history";
import { timeAgo } from "../history";
import { outcomeWord } from "./Bits";
import { msg, t } from "../i18n";

export interface Command {
  id: string;
  group: "Go to" | "Examples" | "Recent runs";
  label: string;
  hint?: string;
  icon: ReactNode;
  run: () => void;
}

interface Props {
  history: HistoryEntry[];
  onNavigate: (to: string) => void;
  onLoadExample: (key: string) => void;
  onOpenRun: (entry: HistoryEntry) => void;
  onGuide: () => void;
  onClose: () => void;
}

export function buildCommands({ history, onNavigate, onLoadExample, onOpenRun, onGuide }: Omit<Props, "onClose">): Command[] {
  const icon = (n: ReactNode) => n;
  const goto: Command[] = [
    { id: "go-overview", group: msg("Go to"), label: t("Overview"), icon: icon(<LayoutDashboard size={15} aria-hidden />), run: () => onNavigate("#/") },
    { id: "go-scenarios", group: msg("Go to"), label: t("Scenarios"), icon: icon(<FileCode size={15} aria-hidden />), run: () => onNavigate("#/scenarios") },
    { id: "go-load", group: msg("Go to"), label: t("Load a scenario"), icon: icon(<Upload size={15} aria-hidden />), run: () => onNavigate("#/scenarios/new") },
    { id: "go-run", group: msg("Go to"), label: t("Run"), icon: icon(<Play size={15} aria-hidden />), run: () => onNavigate("#/run") },
    { id: "go-runs", group: msg("Go to"), label: t("Runs"), icon: icon(<History size={15} aria-hidden />), run: () => onNavigate("#/runs") },
    { id: "go-guide", group: msg("Go to"), label: t("Start guided demo"), icon: icon(<Compass size={15} aria-hidden />), run: onGuide },
  ];
  const examples: Command[] = BUILTIN_EXAMPLES.map((ex) => ({
    id: `example-${ex.key}`,
    group: msg("Examples"),
    label: t("Load {name}", { name: ex.label }),
    hint: t("example"),
    icon: <FileCode size={15} aria-hidden />,
    run: () => onLoadExample(ex.key),
  }));
  const runs: Command[] = history.slice(0, 8).map((e) => ({
    id: `run-${e.run_id}`,
    group: msg("Recent runs"),
    label: `${e.scenario_id} · ${outcomeWord(e.state, e.outcome)}`,
    hint: timeAgo(e.started_at),
    icon: <History size={15} aria-hidden />,
    run: () => onOpenRun(e),
  }));
  return [...goto, ...examples, ...runs];
}

export function filterCommands(commands: Command[], query: string): Command[] {
  const words = query.toLowerCase().split(/\s+/).filter(Boolean);
  if (words.length === 0) return commands;
  return commands.filter((c) => {
    const text = `${t(c.group)} ${c.label} ${c.hint ?? ""}`.toLowerCase();
    return words.every((w) => text.includes(w));
  });
}

// Ctrl K / ⌘K: jump to a page, load an example or reopen a recent run.
// Keyboard model follows the combobox pattern: focus stays in the input, arrows move the
// active option, Enter runs it, Escape closes and returns focus to where it was.
export default function CommandPalette(props: Props) {
  const { onClose } = props;
  const [query, setQuery] = useState("");
  const [active, setActive] = useState(0);
  const input = useRef<HTMLInputElement>(null);
  const list = useRef<HTMLUListElement>(null);
  const commands = useMemo(() => buildCommands(props), [props]);
  const shown = filterCommands(commands, query);
  const current = Math.min(active, Math.max(shown.length - 1, 0));

  useEffect(() => {
    const opener = document.activeElement as HTMLElement | null;
    input.current?.focus();
    return () => opener?.focus?.();
  }, []);

  useEffect(() => {
    list.current?.querySelector<HTMLElement>(`[data-index="${current}"]`)?.scrollIntoView?.({ block: "nearest" });
  }, [current]);

  function choose(c: Command | undefined) {
    if (!c) return;
    onClose();
    c.run();
  }

  function onKeyDown(e: KeyboardEvent) {
    if (e.key === "ArrowDown") {
      e.preventDefault();
      setActive((current + 1) % Math.max(shown.length, 1));
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      setActive((current - 1 + shown.length) % Math.max(shown.length, 1));
    } else if (e.key === "Enter") {
      e.preventDefault();
      choose(shown[current]);
    } else if (e.key === "Escape") {
      e.preventDefault();
      onClose();
    } else if (e.key === "Tab") {
      // Nothing else in the palette takes focus.
      e.preventDefault();
    }
  }

  let lastGroup = "";
  return (
    <div className="scrim palette-scrim" onMouseDown={(e) => e.target === e.currentTarget && onClose()}>
      <div className="palette" role="dialog" aria-modal="true" aria-label={t("Command palette")} onKeyDown={onKeyDown}>
        <div className="palette-input">
          <Search size={16} aria-hidden />
          <input
            ref={input}
            role="combobox"
            aria-expanded="true"
            aria-controls="palette-list"
            aria-autocomplete="list"
            aria-activedescendant={shown[current] ? `cmd-${shown[current].id}` : undefined}
            aria-label={t("Search pages, examples and runs")}
            placeholder={t("Search pages, examples and runs")}
            value={query}
            onChange={(e) => {
              setQuery(e.target.value);
              setActive(0);
            }}
          />
          <kbd>Esc</kbd>
        </div>
        <ul id="palette-list" role="listbox" aria-label={t("Commands")} ref={list} className="palette-list">
          {shown.map((c, i) => {
            const head = c.group !== lastGroup ? c.group : null;
            lastGroup = c.group;
            return (
              <li key={c.id} role="presentation">
                {head && (
                  <p className="palette-group" aria-hidden="true">
                    {t(head)}
                  </p>
                )}
                <div
                  id={`cmd-${c.id}`}
                  role="option"
                  aria-selected={i === current}
                  data-index={i}
                  className="palette-item"
                  onMouseMove={() => setActive(i)}
                  onMouseDown={(e) => e.preventDefault()}
                  onClick={() => choose(c)}
                >
                  {c.icon}
                  <span className="palette-label">{c.label}</span>
                  {c.hint && <span className="palette-hint">{c.hint}</span>}
                </div>
              </li>
            );
          })}
        </ul>
        {shown.length === 0 && <p className="palette-empty">{t("Nothing matches “{query}”.", { query })}</p>}
        <p className="palette-foot">
          <kbd>↑</kbd> <kbd>↓</kbd> {t("to move")} · <kbd>Enter</kbd> {t("to open")}
        </p>
      </div>
    </div>
  );
}
