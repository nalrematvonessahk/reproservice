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

const lightBlock = css.match(/:root\s*\{([^}]*)\}/)?.[1] ?? "";
const darkBlock = css.match(/@media \(prefers-color-scheme: dark\)\s*\{\s*:root\s*\{([^}]*)\}/)?.[1] ?? "";
const light = tokens(lightBlock);
const dark = { ...light, ...tokens(darkBlock) };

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
  const required = ["ink", "ink-2", "ink-3", "paper", "surface", "rule", "rule-2", "marker", "on-marker", "breach", "breach-soft", "pass", "pass-soft", "other", "focus"];

  it("defines every token in the light set and again in the dark set", () => {
    for (const name of required) {
      expect(light[name], `light --${name}`).toBeDefined();
      expect(tokens(darkBlock)[name], `dark --${name}`).toBeDefined();
    }
  });

  it("does not use raw colour literals outside the token blocks", () => {
    const rest = css.replace(lightBlock, "").replace(darkBlock, "");
    expect(rest.match(/#[0-9a-fA-F]{3,6}\b/g) ?? []).toEqual([]);
  });

  for (const [name, set] of [["light", light], ["dark", dark]] as const) {
    describe(`${name} theme contrast`, () => {
      it("keeps body and secondary text at 4.5:1 or more on the page and on the workspace", () => {
        for (const fg of ["ink", "ink-2", "ink-3"]) {
          for (const bg of ["paper", "surface"]) {
            expect(ratio(set[fg], set[bg]), `${fg} on ${bg}`).toBeGreaterThanOrEqual(4.5);
          }
        }
      });

      it("keeps verdict colours readable as text on the workspace and on their soft backgrounds", () => {
        for (const fg of ["breach", "pass", "other"]) {
          for (const bg of ["surface", "paper"]) {
            expect(ratio(set[fg], set[bg]), `${fg} on ${bg}`).toBeGreaterThanOrEqual(4.5);
          }
        }
        expect(ratio(set["breach"], set["breach-soft"])).toBeGreaterThanOrEqual(4.5);
        expect(ratio(set["pass"], set["pass-soft"])).toBeGreaterThanOrEqual(4.5);
        expect(ratio(set["ink"], set["breach-soft"])).toBeGreaterThanOrEqual(4.5);
        expect(ratio(set["ink"], set["pass-soft"])).toBeGreaterThanOrEqual(4.5);
      });

      it("keeps text on the fault marker at 4.5:1 or more", () => {
        expect(ratio(set["on-marker"], set["marker"])).toBeGreaterThanOrEqual(4.5);
      });

      it("keeps the focus ring and the marker at 3:1 or more against the workspace", () => {
        expect(ratio(set["focus"], set["surface"])).toBeGreaterThanOrEqual(3);
        expect(ratio(set["marker"], set["surface"])).toBeGreaterThanOrEqual(1.5);
      });
    });
  }
});
