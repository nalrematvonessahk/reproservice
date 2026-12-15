import { describe, expect, it } from "vitest";
import { GUIDE_EXAMPLE_KEY, GUIDE_SCENARIO, GUIDE_STEPS, placeCard, unionBox } from "./guide";
import type { GuideContext } from "./guide";
import { BUILTIN_EXAMPLES } from "./examples";
import type { ReduceResult, Run, Scenario } from "./types";

const empty: GuideContext = { scenario: null, run: null, reduction: null, reduceFailed: false, comparison: null };
const step = (id: string) => GUIDE_STEPS.find((s) => s.id === id)!;
const run = (state: string, outcome?: string) => ({ run_id: "r", state, outcome }) as unknown as Run;

describe("guide script", () => {
  it("explains the built-in example it loads", () => {
    const ex = BUILTIN_EXAMPLES.find((e) => e.key === GUIDE_EXAMPLE_KEY);
    const sc = ex?.scenario as Scenario;
    expect(sc.id).toBe(GUIDE_SCENARIO);
    // The copy of the "faults" step: two faults, a dropped answer and a 50 ms delay.
    expect(sc.interventions.map((i) => i.action.type)).toEqual(["drop_response_after_success", "delay"]);
    expect(sc.interventions[1].action.delay_ms).toBe(50);
  });

  it("waits for the original failure and does not accept another outcome", () => {
    const s = step("run");
    expect(s.done!(empty)).toBe(false);
    expect(s.problem!({ ...empty, run: run("RUNNING") })).toBeNull();
    for (const other of [run("COMPLETED", "PASS"), run("INFRA_ERROR"), run("CANCELLED")]) {
      expect(s.done!({ ...empty, run: other })).toBe(false);
      expect(s.problem!({ ...empty, run: other })).toContain("without the original failure");
    }
    expect(s.done!({ ...empty, run: run("COMPLETED", "ORIGINAL_FAILURE") })).toBe(true);
  });

  it("accepts only a confirmed minimal reduction", () => {
    const s = step("reduce");
    const result = { confirmed: true, one_minimal: true } as ReduceResult;
    expect(s.done!({ ...empty, reduction: result })).toBe(true);
    for (const bad of [{ ...result, confirmed: false }, { ...result, one_minimal: false }]) {
      expect(s.done!({ ...empty, reduction: bad })).toBe(false);
      expect(s.problem!({ ...empty, reduction: bad })).toContain("did not finish");
    }
    expect(s.problem!({ ...empty, reduceFailed: true })).toContain("did not finish");
  });

  it("accepts a comparison only without faults and with every run passing", () => {
    const s = step("verify");
    const pass = run("COMPLETED", "PASS");
    const fail = run("COMPLETED", "ORIGINAL_FAILURE");
    expect(s.done!({ ...empty, comparison: { activeIds: [], runs: [pass, pass, pass] } })).toBe(true);
    expect(s.done!({ ...empty, comparison: { activeIds: [], runs: [] } })).toBe(false);
    expect(s.problem!({ ...empty, comparison: { activeIds: ["fault-1"], runs: [fail] } })).toContain("Choose None active");
    expect(s.problem!({ ...empty, comparison: { activeIds: [], runs: [pass, fail] } })).toContain("Not every run passed");
  });
});

describe("guide geometry", () => {
  const view = { width: 1440, height: 900 };
  const card = { width: 400, height: 420 };

  it("sits beside the target without covering it", () => {
    expect(placeCard({ left: 260, top: 200, width: 240, height: 120 }, card, view)).toEqual({ left: 516, top: 200 });
    expect(placeCard({ left: 1120, top: 60, width: 320, height: 800 }, card, view).left).toBe(704);
  });

  it("always stays inside the window", () => {
    for (const target of [null, { left: 0, top: 0, width: 1440, height: 900 }, { left: 1300, top: 880, width: 100, height: 400 }]) {
      const p = placeCard(target, card, view);
      expect(p.left).toBeGreaterThanOrEqual(12);
      expect(p.top).toBeGreaterThanOrEqual(12);
      expect(p.left + card.width).toBeLessThanOrEqual(view.width - 12);
      expect(p.top + card.height).toBeLessThanOrEqual(view.height - 12);
    }
  });

  it("outlines several elements as one and ignores hidden ones", () => {
    const hidden = { left: 0, top: 0, width: 0, height: 0 };
    expect(unionBox([hidden])).toBeNull();
    expect(unionBox([hidden, { left: 10, top: 10, width: 50, height: 20 }, { left: 30, top: 60, width: 100, height: 30 }])).toEqual({ left: 10, top: 10, width: 120, height: 80 });
  });
});
