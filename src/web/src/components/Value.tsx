import { useEffect, useRef, useState } from "react";
import { middle } from "../text";

interface TruncProps {
  value: string;
  max?: number;
  className?: string;
  // Inside another control (a button): title only, no tab stop of its own.
  inert?: boolean;
}

// Copyable data in mono. When it is shortened, the full value is in the title (hover)
// and replaces the short form while the element has keyboard focus.
export function Trunc({ value, max = 24, className, inert }: TruncProps) {
  const [open, setOpen] = useState(false);
  const short = middle(value, max);
  if (short === value) return <code className={className}>{value}</code>;
  if (inert) {
    return (
      <code className={`trunc${className ? ` ${className}` : ""}`} title={value}>
        {short}
      </code>
    );
  }
  return (
    <code
      className={`trunc${open ? " open" : ""}${className ? ` ${className}` : ""}`}
      title={value}
      tabIndex={0}
      onFocus={() => setOpen(true)}
      onBlur={() => setOpen(false)}
    >
      {open ? value : short}
    </code>
  );
}

interface CopyProps {
  text: string;
  label: string;
  className?: string;
}

// Copy with a quiet confirmation that clears itself; the label stays the accessible name
// so the button keeps its identity while it says "Copied".
export function CopyButton({ text, label, className }: CopyProps) {
  const [state, setState] = useState<"idle" | "copied" | "failed">("idle");
  const timer = useRef<ReturnType<typeof setTimeout>>();
  useEffect(() => () => clearTimeout(timer.current), []);
  async function copy() {
    try {
      await navigator.clipboard.writeText(text);
      setState("copied");
    } catch {
      setState("failed");
    }
    clearTimeout(timer.current);
    timer.current = setTimeout(() => setState("idle"), 2000);
  }
  return (
    <button type="button" className={`copy ${className ?? ""}`.trim()} onClick={copy} data-state={state}>
      <span className="copy-sizer" aria-hidden="true">
        {label.length >= "Copied".length ? label : "Copied"}
      </span>
      <span className="copy-label">{state === "copied" ? "Copied" : state === "failed" ? "Copy failed" : label}</span>
      <span className="visually-hidden" aria-live="polite">
        {state === "copied" ? "Copied to the clipboard" : state === "failed" ? "The browser did not allow copying" : ""}
      </span>
    </button>
  );
}
