import { CircleCheck, Diamond, Hourglass, Loader, Minus, ServerCrash, Square, TriangleAlert } from "lucide-react";

export type GlyphKind = "breach" | "pass" | "other" | "timeout" | "inapplicable" | "run" | "cancelled" | "infra" | "neutral";

// One icon per state (DESIGN.md, status vocabulary). The colour comes from the g-* class;
// the word next to the icon is always rendered by the caller, never colour alone.
export default function Glyph({ kind, size = 14 }: { kind: GlyphKind; size?: number }) {
  const props = { className: `glyph g-${kind}`, size, strokeWidth: 2, "aria-hidden": true, focusable: false } as const;
  switch (kind) {
    case "breach":
      return <TriangleAlert {...props} />;
    case "pass":
      return <CircleCheck {...props} />;
    case "other":
      return <Diamond {...props} />;
    case "timeout":
      return <Hourglass {...props} />;
    case "inapplicable":
      return <Minus {...props} />;
    case "run":
      return <Loader {...props} />;
    case "cancelled":
      return <Square {...props} />;
    case "infra":
      return <ServerCrash {...props} />;
    default:
      return (
        <svg className="glyph g-neutral" width={size} height={size} viewBox="0 0 12 12" aria-hidden="true" focusable="false">
          <circle cx="6" cy="6" r="2" fill="currentColor" />
        </svg>
      );
  }
}
