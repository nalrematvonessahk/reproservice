import type { ReactNode } from "react";
import { Zap } from "lucide-react";
import type { Outcome, RunState } from "../types";
import Glyph from "./Glyph";
import { badgeForRun, glyphForRun } from "./StatusBadge";
import { msg, t } from "../i18n";

const WORDS: Record<string, string> = {
  ORIGINAL_FAILURE: msg("Original failure"),
  PASS: msg("Pass"),
  OTHER_FAILURE: msg("Other failure"),
  TIMEOUT: msg("Timeout"),
  INAPPLICABLE: msg("Inapplicable"),
  CANCELLED: msg("Cancelled"),
  INFRA_ERROR: msg("Infra error"),
  COMPLETED: msg("Completed"),
};

export function outcomeWord(state: RunState, outcome?: Outcome): string {
  const { text, tone } = badgeForRun(state, outcome);
  if (tone === "tone-progress") return t("Running");
  return WORDS[text] ? t(WORDS[text]) : text;
}

// A static badge for lists and tables. StatusBadge is a live region for the one run on screen;
// this one is not, so a long list does not chatter in screen readers.
export function OutcomeBadge({ state, outcome }: { state: RunState; outcome?: Outcome }) {
  const { tone } = badgeForRun(state, outcome);
  return (
    <span className={`badge ${tone}`}>
      <Glyph kind={glyphForRun(state, outcome)} size={12} />
      {outcomeWord(state, outcome)}
    </span>
  );
}

export function FaultChip({ children }: { children: ReactNode }) {
  return (
    <span className="fault-chip">
      <Zap size={12} aria-hidden />
      {children}
    </span>
  );
}

// Kept faults as filled amber cells, the rest as outlined slots (never a dark fill).
export function KeptBar({ kept, total, label }: { kept: number; total: number; label?: string }) {
  const cells = Math.max(total, 0);
  return (
    <span className="kept" role="img" aria-label={label ?? t("{n} of {total} faults kept", { n: kept, total })}>
      {Array.from({ length: cells }, (_, i) => (
        <span key={i} className={i < kept ? "cell on" : "cell"} />
      ))}
    </span>
  );
}

interface EmptyProps {
  icon: ReactNode;
  title: string;
  children?: ReactNode;
  action?: ReactNode;
}

export function EmptyState({ icon, title, children, action }: EmptyProps) {
  return (
    <div className="empty">
      <span className="icon-box" aria-hidden="true">
        {icon}
      </span>
      <h2>{title}</h2>
      {children && <p>{children}</p>}
      {action}
    </div>
  );
}
