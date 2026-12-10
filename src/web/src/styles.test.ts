import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";

const css = readFileSync(new URL("./styles.css", import.meta.url), "utf8");

const rule = (sel: string) => {
  const m = css.match(new RegExp("(?:^|\\n)" + sel.replace(/[.*+?^${}()|[\]\\]/g, "\\$&") + "\\s*\\{([^}]*)\\}"));
  return m ? m[1] : "";
};

function tokens(block: string): Record<string, string> {
  const out: Record<string, string> = {};
  for (const m of block.matchAll(/--([a-z0-9-]+)\s*:\s*(#[0-9a-fA-F]{6})\s*;/g)) out[m[1]] = m[2];
  return out;
}

// One dark theme (DESIGN.md): every token is defined once in the :root block.
const tokenBlock = css.match(/:root\s*\{([^}]*)\}/)?.[1] ?? "";
const t = tokens(tokenBlock);

const luminance = (hex: string) => {
  const [r, g, b] = [1, 3, 5]
    .map((i) => parseInt(hex.slice(i, i + 2), 16) / 255)
    .map((c) => (c <= 0.03928 ? c / 12.92 : Math.pow((c + 0.055) / 1.055, 2.4)));
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
};
const ratio = (a: string, b: string) => {
  const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x);
  return (hi + 0.05) / (lo + 0.05);
};

describe("styles.css keyboard accessibility", () => {
  it("keeps the upload input focusable (not display:none / visibility:hidden)", () => {
    const body = rule(".file-label input");
    expect(body).not.toBe("");
    expect(body).not.toMatch(/display\s*:\s*none/);
    expect(body).not.toMatch(/visibility\s*:\s*hidden/);
  });

  it("does not break normal words mid-word in the compare panel (long ids may wrap)", () => {
    const body = rule(".compare-env");
    expect(body).not.toMatch(/word-break\s*:\s*break-all/);
    expect(body).toMatch(/overflow-wrap\s*:\s*anywhere/);
  });

  it("shows a focus ring on the label when its input has focus", () => {
    expect(rule(".file-label:focus-within")).toMatch(/outline\s*:\s*\d+px solid/);
  });

  it("shows a visible focus ring on every focusable element and on trace marks", () => {
    expect(rule(":focus-visible")).toMatch(/outline\s*:\s*2px solid var\(--focus\)/);
    expect(rule(".lanes .ev:focus-visible .hit")).toMatch(/stroke\s*:\s*var\(--focus\)/);
  });

  it("respects reduced motion", () => {
    expect(css).toMatch(/@media \(prefers-reduced-motion: reduce\)\s*\{[^@]*animation\s*:\s*none/);
  });

  it("makes the idempotency key field a 44px touch target too", () => {
    const block = css.match(/@media \(pointer: coarse\), \(max-width: 760px\)\s*\{\s*([^{}]*)\{[^}]*min-height\s*:\s*44px/)?.[1] ?? "";
    expect(block).toContain(".key-details input");
  });

  it("gives touch targets at least 44px on coarse pointers and narrow screens", () => {
    expect(css).toMatch(/@media \(pointer: coarse\), \(max-width: 760px\)\s*\{[^@]*min-height\s*:\s*44px/);
  });
});

describe("design tokens", () => {
  const required = [
    "bg", "panel", "panel-2", "panel-3", "line", "line-2", "fg", "fg-2", "fg-3", "on-light",
    "fault", "fault-soft", "breach", "breach-soft", "pass", "pass-soft", "other", "other-soft",
    "info", "info-soft", "slot-empty", "neutral-line", "focus",
  ];

  it("defines every token in the :root block", () => {
    for (const name of required) expect(t[name], `--${name}`).toBeDefined();
  });

  it("does not use raw colour literals outside the token block", () => {
    const rest = css.replace(tokenBlock, "");
    expect(rest.match(/#[0-9a-fA-F]{3,8}\b/g) ?? []).toEqual([]);
  });

  it("keeps body and secondary text at 4.5:1 or more on the page and on panels", () => {
    for (const fg of ["fg", "fg-2", "fg-3"]) {
      for (const bg of ["bg", "panel", "panel-2"]) {
        expect(ratio(t[fg], t[bg]), `${fg} on ${bg}`).toBeGreaterThanOrEqual(4.5);
      }
    }
    for (const fg of ["fg", "fg-2"]) expect(ratio(t[fg], t["panel-3"]), `${fg} on panel-3`).toBeGreaterThanOrEqual(4.5);
  });

  it("keeps verdict and fault colours readable as text on panels and on their soft fills", () => {
    for (const c of ["breach", "pass", "other", "fault", "info"]) {
      expect(ratio(t[c], t.panel), `${c} on panel`).toBeGreaterThanOrEqual(4.5);
      expect(ratio(t[c], t[`${c}-soft`]), `${c} on ${c}-soft`).toBeGreaterThanOrEqual(4.5);
      expect(ratio(t.fg, t[`${c}-soft`]), `fg on ${c}-soft`).toBeGreaterThanOrEqual(4.5);
    }
  });

  it("keeps text on the primary button at 4.5:1 or more", () => {
    expect(ratio(t["on-light"], t.fg)).toBeGreaterThanOrEqual(4.5);
  });

  it("keeps the focus ring at 3:1 or more against the page and panels", () => {
    for (const bg of ["bg", "panel", "panel-2"]) expect(ratio(t.focus, t[bg]), `focus on ${bg}`).toBeGreaterThanOrEqual(3);
  });

  it("never draws an empty indicator dark on dark: slot outlines reach 3:1", () => {
    for (const bg of ["bg", "panel", "panel-2"]) expect(ratio(t["slot-empty"], t[bg]), `slot-empty on ${bg}`).toBeGreaterThanOrEqual(3);
  });
});
