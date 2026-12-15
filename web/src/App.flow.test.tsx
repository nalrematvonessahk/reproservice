// @vitest-environment jsdom
// Drives the real <App/> through the main workflow (scenario -> run -> timeline -> reduce ->
// compare -> export) against an in-memory fake of the controller whose JSON shapes were
// checked against the live controller (see api.live.test.ts). It catches wiring, state and
// rendering bugs; it does not replace a look at the page in a real browser.
import { act } from "react-dom/test-utils";
import { createRoot, Root } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import App from "./App";
import { ev } from "./fixtures";
import type { RunEvent } from "./types";

(globalThis as unknown as { IS_REACT_ACT_ENVIRONMENT: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

interface FakeRun {
  version: string;
  run_id: string;
  key: string;
  active: string[];
  polls: number;
}

function startFakeController(
  opts: { eventsNull?: boolean; reduceDelayMs?: number; exportStatus?: number; failRunPolls?: number; cancelNotRunning?: boolean; failFinalEvents?: number; envMismatch?: boolean; infraError?: boolean; reduceMismatch?: boolean } = {}
) {
  let failPolls = opts.failRunPolls ?? 0;
  let failEvents = opts.failFinalEvents ?? 0;
  let versions = 0;
  const runs: FakeRun[] = [];
  const calls: string[] = [];
  const events: RunEvent[] = [
    ev("e1", { source: "orders", target: "payments", phase: "response", result: "forwarded", status_code: 200, created_at: "2026-11-21T10:00:00.100100Z" }),
    ev("e2", { source: "orders", target: "payments", phase: "fault", result: "dropped", action_id: "fault-1", parent_event_id: "e1", created_at: "2026-11-21T10:00:00.100200Z" }),
    ev("e3", { source: "orders", target: "inventory", phase: "response", result: "forwarded", status_code: 200, created_at: "2026-11-21T10:00:00.300000Z" }),
  ];
  const wire = (r: FakeRun) => ({
    run_id: r.run_id, scenario_id: "multi-fault-demo", version_id: r.version, idempotency_key: r.key,
    state: r.polls < 2 ? "RUNNING" : opts.infraError ? "INFRA_ERROR" : "COMPLETED",
    ...(r.polls < 2 || opts.infraError ? (r.polls >= 2 ? { stop_reason: "health_check_failed" } : {}) : { outcome: r.active.includes("fault-1") ? "ORIGINAL_FAILURE" : "PASS" }),
    active_intervention_ids: r.active, created_at: "t", updated_at: "t",
  });
  const j = (body: unknown, status = 200) =>
    new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });

  const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = new URL(String(input));
    const path = url.pathname;
    const method = init?.method ?? "GET";
    calls.push(`${method} ${path}${url.search}`);
    if (method === "POST" && path === "/api/scenarios") {
      const repin = url.searchParams.get("repin") === "true";
      if (opts.envMismatch && !repin) {
        return j({ code: "ENVIRONMENT_MISMATCH", message: "The scenario was recorded in a different environment.", correlation_id: "corr-env", mismatches: [{ field: "seed_hash", pinned: "sha256:old", actual: "sha256:stand" }] }, 409);
      }
      if (repin && opts.reduceMismatch) return j({ code: "DB_ERROR", message: "repin failed", correlation_id: "corr-repin" }, 500);
      const environment = { compose_profile: "orders-demo", seed_id: "seed-001", seed_hash: "sha256:stand", checkout_timeout_ms: 15000, image_digests: {} };
      return j({ schema_version: 1, version_id: `ver-${++versions}`, scenario_id: "multi-fault-demo", environment });
    }
    if (method === "POST" && path === "/api/runs") {
      const body = JSON.parse(String(init?.body));
      const existing = runs.find((r) => r.key === body.idempotency_key);
      if (existing) return j(wire(existing));
      const r: FakeRun = { version: body.version_id, run_id: `run-${runs.length + 1}`, key: body.idempotency_key, active: body.active_intervention_ids ?? ["fault-1", "fault-2-decoy"], polls: 0 };
      runs.push(r);
      return j({ run_id: r.run_id }, 202);
    }
    const m = path.match(/^\/api\/runs\/([^/]+)(\/.*)?$/);
    if (m) {
      const r = runs.find((x) => x.run_id === m[1]);
      if (!r) return j({ code: "RUN_NOT_FOUND", message: "run not found", correlation_id: "corr-x" }, 404);
      if (!m[2]) {
        if (failPolls > 0) { failPolls--; return j({ code: "UNAVAILABLE", message: "controller restarting", correlation_id: "" }, 503); }
        r.polls++;
        return j(wire(r));
      }
      if (m[2] === "/events") {
        if (r.polls < 2 || opts.eventsNull || opts.infraError) return j({ events: null, cursor: "" });
        if (failEvents > 0) { failEvents--; return j({ code: "DB_ERROR", message: "db hiccup", correlation_id: "" }, 500); }
        // like the real controller: the cursor is millisecond-truncated, so the last
        // event of the previous page comes back again
        const after = url.searchParams.get("cursor");
        const list = after ? events.slice(1) : events;
        return j({ events: list, cursor: "1795281068114" });
      }
      if (m[2] === "/reduce") {
        if (opts.reduceMismatch) return j({ code: "ENVIRONMENT_MISMATCH", message: "different environment", correlation_id: "corr-env", mismatches: [{ field: "seed_hash", pinned: "a", actual: "b" }] }, 409);
        await new Promise((res) => setTimeout(res, opts.reduceDelayMs ?? 0));
        return j({ reduction_id: "red-1", run_id: r.run_id, algorithm: "ddmin", state: "COMPLETED", accepted_intervention_ids: ["fault-1"], runs_used: 7, max_runs: 100, stop_reason: "minimal", unstable: false, confirmed: true, one_minimal: true, confirmation_runs: 6, cache_hits: 0, skipped_invalid: 0, duration_ms: 10 });
      }
      if (m[2] === "/cancel") return j(opts.cancelNotRunning ? { status: "not_running", state: "COMPLETED" } : { status: "cancel_requested" });
      if (m[2] === "/export") {
        if (opts.exportStatus) return j({ code: "DB_ERROR", message: "db down", correlation_id: "corr-9" }, opts.exportStatus);
        return j({ schema_version: 1, run: wire(r), events: opts.eventsNull ? null : events });
      }
    }
    return j({ code: "NOT_FOUND", message: path, correlation_id: "" }, 404);
  });
  vi.stubGlobal("fetch", fetchMock);
  return { calls, runs };
}

let container: HTMLDivElement;
let root: Root;

beforeEach(() => {
  // The workflow starts on the "Load a scenario" page; Overview is the default route.
  window.location.hash = "#/scenarios/new";
  window.localStorage.clear();
  container = document.createElement("div");
  document.body.appendChild(container);
  root = createRoot(container);
});
afterEach(() => {
  act(() => root.unmount());
  container.remove();
  vi.unstubAllGlobals();
});

const text = () => container.textContent ?? "";
const button = (label: RegExp | string) =>
  Array.from(container.querySelectorAll("button")).find((b) =>
    typeof label === "string" ? b.textContent === label : label.test(b.textContent ?? "")
  ) as HTMLButtonElement | undefined;

async function click(label: RegExp | string) {
  const b = button(label);
  if (!b) throw new Error(`button not found: ${label}\n${text().slice(0, 400)}`);
  if (b.disabled) throw new Error(`button disabled: ${label}`);
  await act(async () => { b.click(); });
}
// React tracks the value property itself, so set it through the element's prototype.
function setNativeValue(el: HTMLElement, value: string) {
  Object.getOwnPropertyDescriptor(Object.getPrototypeOf(el), "value")!.set!.call(el, value);
}
async function choose(id: string, value: string) {
  const el = container.querySelector(`#${id}`) as HTMLSelectElement;
  await act(async () => {
    setNativeValue(el, value);
    el.dispatchEvent(new Event("change", { bubbles: true }));
  });
}
async function typeInto(el: HTMLTextAreaElement, value: string) {
  await act(async () => {
    setNativeValue(el, value);
    el.dispatchEvent(new Event("input", { bubbles: true }));
  });
}
async function useExample(key: string) {
  const b = container.querySelector(`#example-${key}`) as HTMLButtonElement | null;
  if (!b) throw new Error(`example not found: ${key}`);
  await act(async () => { b.click(); });
}
async function goStep(label: string) {
  const b = Array.from(container.querySelectorAll<HTMLButtonElement>(".steps button")).find((x) => x.textContent?.endsWith(label));
  if (!b) throw new Error(`step not found: ${label}`);
  if (b.disabled) throw new Error(`step disabled: ${label}`);
  await act(async () => { b.click(); });
}
const stepButton = (label: string) =>
  Array.from(container.querySelectorAll<HTMLButtonElement>(".steps button")).find((x) => x.textContent?.endsWith(label));
async function waitFor(cond: () => boolean, what: string, ms = 8000) {
  const t0 = Date.now();
  while (!cond()) {
    if (Date.now() - t0 > ms) throw new Error(`timed out waiting for: ${what}\n${text().slice(0, 600)}`);
    await act(async () => { await new Promise((r) => setTimeout(r, 25)); });
  }
}
async function loadMultiFaultAndRun() {
  await act(async () => { root.render(<App />); });
  await useExample("multi-fault");
  await click(/Validate & load scenario/);
  await waitFor(() => !!button("Start run"), "Start run button");
  await click("Start run");
  await waitFor(
    () => (container.querySelector(".top .verdict-chip")?.textContent ?? "").includes("Original failure reproduced"),
    "the top bar to show the original failure"
  );
}

describe("guided demo", () => {
  const title = () => container.querySelector("#guide-h")?.textContent ?? "";
  const onPage = (name: string) => container.querySelectorAll(`[data-guide~="${name}"]`).length;
  async function nextTo(expected: string) {
    await click("Next");
    expect(title()).toBe(expected);
  }

  it("walks through the whole demo, continuing when each action has succeeded", async () => {
    startFakeController();
    window.location.hash = "#/";
    await act(async () => { root.render(<App />); });
    await click("Start guided demo");
    expect(title()).toBe("A customer pays once and is charged twice");
    expect((container.querySelector("#scenario-text") as HTMLTextAreaElement).value).toContain("multi-fault-demo");
    await nextTo("The scenario describes the failure");
    expect(onPage("scenario")).toBe(1);
    await nextTo("Load it into the controller");
    expect(button("Next")).toBeUndefined(); // an action step waits for the action

    await click(/Validate & load scenario/);
    await waitFor(() => title() === "Two faults, and only one is guilty", "the faults step");
    expect(onPage("faults")).toBe(1);
    await nextTo("Run the failure");
    expect(onPage("start")).toBe(1);
    await click("Start run");
    await waitFor(() => title() === "The rule was broken", "the verdict step");
    for (const t of ["verdict", "reduce", "export"]) expect(onPage(t), t).toBe(1);
    expect(onPage("detail")).toBe(2); // heading and chain
    expect(onPage("lanes")).toBe(2); // the second one is on the hidden Reduce step

    // Back to a finished action offers Next instead of jumping forward.
    await click("Back");
    expect(title()).toBe("Run the failure");
    await nextTo("The rule was broken");
    await nextTo("How one order became two charges");
    await nextTo("From the fault to the violation");
    await nextTo("Find the real cause");
    expect(container.querySelector(".steps .current")?.textContent).toContain("Reduce");
    await click("Reduce");
    await waitFor(() => title() === "The noise is gone", "the reduced step");
    expect(container.querySelector(".guide")?.textContent).toContain("Kept 1 of 2 faults: fault-1. It took 7 runs, 6 of them repeats");
    expect(onPage("reduced")).toBe(2); // the marked fault list and the result

    await nextTo("Check the opposite case");
    expect(onPage("verify")).toBe(2);
    await choose("compare-mode", "none");
    await click("Run comparison");
    await waitFor(() => title() === "Before and after", "the comparison step", 15000);
    expect(container.querySelector(".guide")?.textContent).toContain("held in 3 of 3 runs");
    await nextTo("Take the evidence with you");
    await nextTo("What you have just seen");
    await click("Finish");
    expect(container.querySelector(".guide")).toBeNull();
  }, 30000);

  it("stays on the comparison step and says why when faults were still on", async () => {
    startFakeController();
    await act(async () => { root.render(<App />); });
    await click("Guided demo");
    await click("Next");
    await click("Next");
    await click(/Validate & load scenario/);
    await click("Next");
    await click("Start run");
    await waitFor(() => title() === "The rule was broken", "the verdict step");
    for (let i = 0; i < 3; i++) await click("Next");
    await click("Reduce");
    await waitFor(() => title() === "The noise is gone", "the reduced step");
    await click("Next");
    await choose("compare-repeats", "1");
    await click("Run comparison"); // the reduced set is preselected after a reduction
    await waitFor(() => text().includes("still had faults switched on"), "the explanation", 10000);
    expect(title()).toBe("Check the opposite case");
  }, 30000);
});

describe("main workflow", () => {
  it("starts empty with nothing runnable", async () => {
    startFakeController();
    await act(async () => { root.render(<App />); });
    expect(text()).toContain("No scenario loaded");
    expect(text()).toContain("Load a failure scenario");
    expect(container.querySelector(".steps")).toBeNull();
    expect(button("Start run")).toBeUndefined();
    expect(text()).not.toContain("Export JSON");
  });

  it("shows invalid JSON and non-object input without calling the controller", async () => {
    const { calls } = startFakeController();
    await act(async () => { root.render(<App />); });
    const ta = container.querySelector("#scenario-text") as HTMLTextAreaElement;
    for (const [bad, msg] of [["{nope", /INVALID_JSON/], ["[]", /must be a JSON object/], ["null", /must be a JSON object/]] as const) {
      await typeInto(ta, bad);
      await click(/Validate & load scenario/);
      expect(container.querySelector('[role="alert"]')?.textContent).toMatch(msg);
    }
    // only the background reachability check, never a scenario or run call
    expect(calls.filter((c) => !c.endsWith("/healthz"))).toEqual([]);
  });

  it("does not crash on a scenario that omits depends_on", async () => {
    startFakeController();
    await act(async () => { root.render(<App />); });
    const ta = container.querySelector("#scenario-text") as HTMLTextAreaElement;
    const sc = JSON.parse(ta.value);
    for (const iv of sc.interventions) delete iv.depends_on;
    await typeInto(ta, JSON.stringify(sc));
    await click(/Validate & load scenario/);
    await waitFor(() => !!button("Start run"), "Start run button");
    expect(text()).toContain("fault-1");
  });

  it("runs, lists each event once, filters the timeline and resolves the intervention", async () => {
    startFakeController();
    await loadMultiFaultAndRun();
    await waitFor(() => container.querySelectorAll("button.event-row").length === 3, "3 timeline rows (no duplicates)");
    expect(text()).toContain("Showing 3 of 3 event(s)");

    await choose("filter-service", "inventory");
    expect(container.querySelectorAll("button.event-row").length).toBe(1);
    await choose("filter-service", "");
    await choose("filter-phase", "fault");
    expect(container.querySelectorAll("button.event-row").length).toBe(1);
    await choose("filter-phase", "");
    await choose("filter-result", "forwarded");
    await choose("filter-service", "inventory");
    await choose("filter-phase", "fault");
    expect(text()).toContain("No events match the selected filters.");
    await click("Clear filters");
    expect(container.querySelectorAll("button.event-row").length).toBe(3);

    const faultRow = Array.from(container.querySelectorAll("button.event-row")).find((r) => r.getAttribute("aria-label")?.includes("fault/dropped")) as HTMLButtonElement;
    await act(async () => { faultRow.click(); });
    expect(text()).toContain("Event detail");
    expect(text()).toContain("drop_response_after_success");
    expect(text()).toContain("Parent event");
  });

  it("shows an empty timeline when the controller returns events: null", async () => {
    startFakeController({ eventsNull: true });
    await loadMultiFaultAndRun();
    expect(text()).toContain("No events yet");
  });

  it("reduces, offers cancellation while it runs, and reports the result", async () => {
    startFakeController({ reduceDelayMs: 150 });
    await loadMultiFaultAndRun();
    expect(button("Cancel reduction")?.disabled).toBe(true);
    await click("Reduce"); // returns once the click is handled; the reduce request stays pending
    await waitFor(() => button("Cancel reduction")?.disabled === false, "Cancel reduction enabled while reducing");
    expect(button("Start a different run")?.disabled).toBe(true);
    await waitFor(() => text().includes("stop_reason: minimal"), "reduction result");
    expect(text()).toContain("7 of 100 runs");
    expect(text()).toContain("1-minimal");
    expect(button("Cancel reduction")?.disabled).toBe(true);
  });

  it("explains an idempotent replay instead of silently showing the old run", async () => {
    const { runs } = startFakeController();
    await loadMultiFaultAndRun();
    // narrow the selection and press Start again with the same key
    const boxes = container.querySelectorAll<HTMLInputElement>('input[type="checkbox"]');
    await act(async () => { boxes[1].click(); });
    await click("Start run");
    await waitFor(() => text().includes("already used"), "replay notice");
    expect(text()).toContain("not the 1 selected now");
    expect(runs).toHaveLength(1);
  });

  it("compares with repeats and never says 'fixed'", async () => {
    const { runs } = startFakeController();
    await loadMultiFaultAndRun();
    await choose("compare-mode", "none");
    await choose("compare-repeats", "3");
    await click("Run comparison");
    await waitFor(() => text().includes("Result of the candidate set"), "comparison summary", 15000);
    expect(runs).toHaveLength(4);
    expect(runs.slice(1).every((r) => r.active.length === 0)).toBe(true);
    expect(text()).toContain("PASS 3/3");
    expect(text()).toContain("not proof");
    expect(text()).toContain("none pinned");
    expect(text().toLowerCase()).not.toMatch(/\bfixed\b(?!\s*\/)/);
  }, 25000);

  it("a single comparison run draws no conclusion", async () => {
    startFakeController();
    await loadMultiFaultAndRun();
    await choose("compare-repeats", "1");
    await click("Run comparison");
    await waitFor(() => text().includes("not enough to conclude"), "insufficient-repeats message", 10000);
  }, 15000);

  it("exports scenario configuration, outcome and events", async () => {
    startFakeController();
    await loadMultiFaultAndRun();
    await click("Reduce");
    await waitFor(() => text().includes("stop_reason: minimal"), "reduction");
    await click("Export JSON");
    await waitFor(() => !!container.querySelector("pre.export-pre"), "export preview");
    const doc = JSON.parse(container.querySelector("pre.export-pre")!.textContent!);
    expect(doc.schema_version).toBe(1);
    expect(doc.scenario.id).toBe("multi-fault-demo");
    expect(doc.run.outcome).toBe("ORIGINAL_FAILURE");
    expect(doc.events).toHaveLength(3);
    expect(doc.reduction.accepted_intervention_ids).toEqual(["fault-1"]);
    expect(button("Download JSON")?.disabled).toBe(false);
  });

  it("exports a run without events as an empty list and says so", async () => {
    startFakeController({ eventsNull: true });
    await loadMultiFaultAndRun();
    await click("Export JSON");
    await waitFor(() => !!container.querySelector("pre.export-pre"), "export preview");
    expect(JSON.parse(container.querySelector("pre.export-pre")!.textContent!).events).toEqual([]);
    expect(text()).toContain("this run produced no events");
  });

  it("shows an export error with its correlation id and keeps download disabled", async () => {
    startFakeController({ exportStatus: 500 });
    await loadMultiFaultAndRun();
    await click("Export JSON");
    await waitFor(() => text().includes("DB_ERROR"), "export error");
    expect(text()).toContain("corr-9");
    expect(button("Download JSON")?.disabled).toBe(true);
  });

  it("retries the final event fetch so a failed request does not lose the last events", async () => {
    startFakeController({ failFinalEvents: 2 });
    await loadMultiFaultAndRun();
    await waitFor(() => container.querySelectorAll("button.event-row").length === 3, "all events after retries", 10000);
  }, 15000);

  it("keeps Reset and navigation locked while a reduction holds the stand", async () => {
    startFakeController({ reduceDelayMs: 300 });
    await loadMultiFaultAndRun();
    await click("Reduce");
    await waitFor(() => button("Cancel reduction")?.disabled === false, "reduction in flight");
    expect(button("Load another scenario")?.disabled).toBe(true);
    expect(button("Start a different run")?.disabled).toBe(true);
    await waitFor(() => text().includes("stop_reason: minimal"), "reduction result");
    expect(button("Load another scenario")?.disabled).toBe(false);
  });

  it("tells the user when cancelling the reduction had no effect", async () => {
    startFakeController({ reduceDelayMs: 300, cancelNotRunning: true });
    await loadMultiFaultAndRun();
    await click("Reduce");
    await waitFor(() => button("Cancel reduction")?.disabled === false, "reduction in flight");
    await click("Cancel reduction");
    await waitFor(() => text().includes("CANCEL_NOT_APPLIED"), "cancel feedback");
    await waitFor(() => text().includes("stop_reason: minimal"), "reduction result");
    expect(text()).not.toContain("CANCEL_NOT_APPLIED"); // cleared once the reduction reports
  });

  it("falls back to the 'none' set when a replay clears the reduction result", async () => {
    const { runs } = startFakeController();
    await loadMultiFaultAndRun();
    await click("Reduce");
    await waitFor(() => text().includes("stop_reason: minimal"), "reduction");
    await click("Start run"); // same key: replay, clears the reduction
    await waitFor(() => text().includes("already used"), "replay notice");
    expect((container.querySelector("#compare-mode") as HTMLSelectElement).value).toBe("none");
    await choose("compare-repeats", "1");
    await click("Run comparison");
    await waitFor(() => runs.length === 2, "comparison run started");
    expect(runs[1].active).toEqual([]); // what the select shows is what is sent
  });

  it("warns when a reused key belongs to another scenario version", async () => {
    startFakeController();
    await loadMultiFaultAndRun();
    const usedKey = (container.querySelector("#idem-key") as HTMLInputElement).value;
    await click("Load another scenario");
    await useExample("multi-fault");
    await click(/Validate & load scenario/);
    await waitFor(() => !!button("Start run"), "Start run");
    const input = container.querySelector("#idem-key") as HTMLInputElement;
    await act(async () => {
      setNativeValue(input, usedKey);
      input.dispatchEvent(new Event("input", { bubbles: true }));
    });
    await click("Start run");
    await waitFor(() => text().includes("different scenario version"), "version warning");
  });

  it("stops repeating when the comparison is cancelled", async () => {
    const { runs } = startFakeController();
    await loadMultiFaultAndRun();
    await choose("compare-mode", "none");
    await choose("compare-repeats", "5");
    await click("Run comparison");
    expect(button("Load another scenario")?.disabled).toBe(true);
    await click("Cancel comparison");
    await waitFor(() => button("Run comparison")?.disabled === false, "comparison to stop", 15000);
    expect(runs.length - 1).toBeLessThan(5);
    expect(button("Load another scenario")?.disabled).toBe(false);
  }, 20000);

  it("recovers the run view after the controller was unreachable for a while", async () => {
    startFakeController({ failRunPolls: 5 });
    await act(async () => { root.render(<App />); });
    await click(/Validate & load scenario/);
    await waitFor(() => !!button("Start run"), "Start run");
    await click("Start run");
    await waitFor(() => !!container.querySelector('[role="alert"]')?.textContent?.includes("UNAVAILABLE"), "error shown", 12000);
    // the lock must not stay on forever: polling continues and finds the finished run
    await waitFor(() => (container.querySelector(".top .verdict-chip")?.textContent ?? "").includes("Original failure reproduced"), "recovery", 15000);
    expect(container.querySelector('[role="alert"]')).toBeNull();
  }, 30000);

  it("Load another scenario clears everything", async () => {
    startFakeController();
    await loadMultiFaultAndRun();
    await click("Load another scenario");
    expect(text()).toContain("No scenario loaded");
    expect(button("Export JSON")).toBeUndefined();
  });
  it("explains an environment mismatch on import and loads the version pinned to the stand", async () => {
    const { calls } = startFakeController({ envMismatch: true });
    await act(async () => { root.render(<App />); });
    await useExample("multi-fault");
    await click(/Validate & load scenario/);
    await waitFor(() => !!container.querySelector(".mismatch-table"), "mismatch table");
    expect(container.querySelector('[role="alert"]')?.textContent).toMatch(/ENVIRONMENT_MISMATCH/);
    expect(text()).toContain("sha256:old");
    expect(text()).toContain("sha256:stand");
    expect(button("Start run")).toBeUndefined();
    await click("Import for this stand");
    await waitFor(() => !!button("Start run"), "Start run button after the import");
    expect(calls).toContain("POST /api/scenarios?repin=true");
    expect(text()).toContain("sha256:stand");
    expect(container.querySelector(".mismatch-table")).toBeNull();
  });
  it("shows why importing for this stand failed on the step where it was asked", async () => {
    startFakeController({ reduceMismatch: true });
    await loadMultiFaultAndRun();
    await goStep("Reduce");
    await click(/^Reduce/);
    await waitFor(() => !!button(/Import for this stand/), "repin button");
    await click(/Import for this stand/);
    await waitFor(() => text().includes("repin failed"), "repin error");
    const alert = Array.from(container.querySelectorAll('[role="alert"]')).find((a) => a.textContent?.includes("repin failed"))!;
    expect(alert.closest("[hidden]")).toBeNull();
  });

  it("opens the workflow steps one by one as the run progresses", async () => {
    startFakeController();
    await act(async () => { root.render(<App />); });
    expect(stepButton("Run")).toBeUndefined();
    await useExample("multi-fault");
    await click(/Validate & load scenario/);
    await waitFor(() => !!stepButton("Run"), "step strip");
    expect(stepButton("Run")?.disabled).toBe(false);
    expect(["Reduce", "Verify fix", "Export"].map((l) => stepButton(l)?.disabled)).toEqual([true, true, true]);
    await click("Start run");
    await waitFor(() => stepButton("Export")?.disabled === false, "steps after the verdict");
    expect(["Run", "Reduce", "Verify fix", "Export"].map((l) => stepButton(l)?.disabled)).toEqual([false, false, false, false]);
    expect(stepButton("Run")?.getAttribute("aria-current")).toBe("step");
    await goStep("Reduce");
    expect(stepButton("Reduce")?.getAttribute("aria-current")).toBe("step");
    expect(container.querySelector(".reduce")?.parentElement?.hasAttribute("hidden")).toBe(false);
    expect(container.querySelector(".events")?.closest("[hidden]")).not.toBeNull();
    await goStep("Export");
    expect(container.querySelector(".export")?.parentElement?.hasAttribute("hidden")).toBe(false);
    expect(container.querySelector(".detail")).toBeNull();
  });

  it("selects the fault by default and follows its cause chain to the outcome", async () => {
    startFakeController();
    await loadMultiFaultAndRun();
    await waitFor(() => !!container.querySelector(".chain"), "cause chain");
    const chain = container.querySelector(".chain")!.textContent!;
    expect(chain).toContain("Drop response after success on orders to payments");
    expect(chain).toContain("response from payments never reached orders");
    expect(chain).toContain("Invariant multi-fault-demo violated".replace("multi-fault-demo", "payment_exactly_once"));
  });

  it("selects an event from the lanes and shows it in the table and the detail pane", async () => {
    startFakeController();
    await loadMultiFaultAndRun();
    await waitFor(() => container.querySelectorAll("svg.lanes .ev").length >= 3, "lane marks");
    const mark = Array.from(container.querySelectorAll<SVGGElement>("svg.lanes .ev")).find((g) => g.getAttribute("aria-label")?.startsWith("e3"));
    await act(async () => { mark!.dispatchEvent(new MouseEvent("click", { bubbles: true })); });
    expect(container.querySelector(".events tr.selected")?.textContent).toContain("inventory");
    expect(container.querySelector(".detail")?.textContent).toContain("e3");
  });

  it("shows the infra error block with a way to run again", async () => {
    const { calls: infraCalls } = startFakeController({ infraError: true });
    await act(async () => { root.render(<App />); });
    await useExample("multi-fault");
    await click(/Validate & load scenario/);
    await waitFor(() => !!button("Start run"), "Start run");
    await click("Start run");
    await waitFor(() => !!container.querySelector(".infra"), "infra block");
    expect(container.querySelector(".infra")?.getAttribute("role")).toBe("alert");
    expect(text()).toContain("The stand did not start, so nothing was tested");
    expect(text()).not.toContain("Original failure reproduced");
    expect(stepButton("Verify fix")?.disabled).toBe(true);
    await click("Run again");
    await waitFor(() => infraCalls.filter((c) => c === "POST /api/runs").length === 2, "second run request");
  });
});
