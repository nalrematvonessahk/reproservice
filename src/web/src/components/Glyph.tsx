export type GlyphKind = "breach" | "pass" | "other" | "timeout" | "inapplicable" | "run" | "cancelled" | "infra" | "neutral";

export default function Glyph({ kind }: { kind: GlyphKind }) {
  switch (kind) {
    case "breach":
      return (
        <svg className="glyph" width="12" height="11" viewBox="0 0 12 11" aria-hidden="true" focusable="false">
          <path d="M6 0 L12 11 L0 11 Z" fill="var(--breach)" />
        </svg>
      );
    case "pass":
      return (
        <svg className="glyph" width="12" height="12" viewBox="0 0 12 12" aria-hidden="true" focusable="false">
          <circle cx="6" cy="6" r="4.5" fill="none" stroke="var(--pass)" strokeWidth="2" />
        </svg>
      );
    case "other":
      return (
        <svg className="glyph" width="12" height="12" viewBox="0 0 12 12" aria-hidden="true" focusable="false">
          <path d="M6 0.5 L11.5 6 L6 11.5 L0.5 6 Z" fill="var(--other)" />
        </svg>
      );
    case "timeout":
      return (
        <svg className="glyph" width="12" height="12" viewBox="0 0 12 12" aria-hidden="true" focusable="false">
          <circle cx="6" cy="6" r="4.5" fill="none" stroke="var(--ink-2)" strokeWidth="2" strokeDasharray="1.6 2" />
        </svg>
      );
    case "inapplicable":
      return (
        <svg className="glyph" width="12" height="12" viewBox="0 0 12 12" aria-hidden="true" focusable="false">
          <path d="M1 6 H11" stroke="var(--ink-3)" strokeWidth="2.2" />
        </svg>
      );
    case "run":
      return (
        <svg className="glyph" width="12" height="12" viewBox="0 0 12 12" aria-hidden="true" focusable="false">
          <circle cx="6" cy="6" r="4.5" fill="none" stroke="var(--ink-3)" strokeWidth="2" strokeDasharray="3 2.2" />
        </svg>
      );
    case "cancelled":
      return (
        <svg className="glyph" width="12" height="12" viewBox="0 0 12 12" aria-hidden="true" focusable="false">
          <rect x="1.5" y="1.5" width="9" height="9" fill="none" stroke="var(--ink-3)" strokeWidth="2" />
        </svg>
      );
    case "infra":
      return (
        <svg className="glyph" width="12" height="12" viewBox="0 0 12 12" aria-hidden="true" focusable="false">
          <path d="M2 2 L10 10 M10 2 L2 10" stroke="var(--ink)" strokeWidth="2.2" />
        </svg>
      );
    default:
      return (
        <svg className="glyph" width="12" height="12" viewBox="0 0 12 12" aria-hidden="true" focusable="false">
          <circle cx="6" cy="6" r="1.8" fill="var(--ink-3)" />
        </svg>
      );
  }
}
