// @vitest-environment jsdom
import axe from "axe-core";
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { parseHash } from "./router";
import { clearHistory, readHistory, recordRun, timeAgo } from "./history";
import type { HistoryEntry } from "./history";
import Overview from "./pages/Overview";
import Runs from "./pages/Runs";
import Scenarios from "./pages/Scenarios";
import { KeptBar } from "./components/Bits";
import { scenarioFixture } from "./fixtures";

async function violations(node: Element) {
  const result = await axe.run(node, { rules: { "color-contrast": { enabled: false }, region: { enabled: false } } });
  return result.violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(" ")).join(", ")}`);
}

function entry(over: Partial<HistoryEntry> = {}): HistoryEntry {
  return {
    run_id: "run-1",
    version_id: "ver-1",
    scenario_id: scenarioFixture.id,
    invariant_id: scenarioFixture.invariant_id,
    state: "COMPLETED",
    outcome: "ORIGINAL_FAILURE",
    started_at: new Date().toISOString(),
    duration_ms: 118,
    faults_total: 2,
    active_ids: ["drop-payments-response", "delay-inventory"],
    scenario: scenarioFixture,
    ...over,
  };
}

beforeEach(() => window.localStorage.clear());
afterEach(() => {
  vi.restoreAllMocks();
});

describe("routes", () => {
  it("maps hashes to pages and unknown paths to not-found", () => {
    expect(parseHash("")).toBe("overview");
    expect(parseHash("#/")).toBe("overview");
    expect(parseHash("#/scenarios")).toBe("scenarios");
    expect(parseHash("#/scenarios/new")).toBe("load");
    expect(parseHash("#/run")).toBe("workbench");
    expect(parseHash("#/runs/")).toBe("runs");
    expect(parseHash("#/campaigns")).toBe("not-found");
  });
});

describe("local run history", () => {
  it("adds a run once and merges later state into it", () => {
    recordRun(entry({ state: "RUNNING", outcome: undefined }));
    recordRun({ run_id: "run-1", state: "COMPLETED", outcome: "PASS" });
    const all = readHistory();
    expect(all).toHaveLength(1);
    expect(all[0].outcome).toBe("PASS");
    expect(all[0].scenario_id).toBe(scenarioFixture.id);
  });

  it("ignores an update for a run it never saw instead of storing a partial record", () => {
    recordRun({ run_id: "unknown", state: "COMPLETED" });
    expect(readHistory()).toEqual([]);
  });

  it("survives corrupt storage and can be cleared", () => {
    window.localStorage.setItem("reproservice.history.v1", "{not json");
    expect(readHistory()).toEqual([]);
    recordRun(entry());
    clearHistory();
    expect(readHistory()).toEqual([]);
  });

  it("says how long ago a run started", () => {
    const now = Date.parse("2026-12-10T12:00:00Z");
    expect(timeAgo("2026-12-10T11:59:30Z", now)).toBe("just now");
    expect(timeAgo("2026-12-10T11:40:00Z", now)).toBe("20 min ago");
    expect(timeAgo("2026-12-10T09:00:00Z", now)).toBe("3 h ago");
  });
});

describe("kept-faults bar", () => {
  it("draws kept faults filled and the rest as outlined slots, with the count in its label", () => {
    const { container } = render(<KeptBar kept={1} total={4} />);
    expect(screen.getByRole("img", { name: "1 of 4 faults kept" })).toBeInTheDocument();
    expect(container.querySelectorAll(".cell.on")).toHaveLength(1);
    expect(container.querySelectorAll(".cell:not(.on)")).toHaveLength(3);
  });
});

describe("<Overview/>", () => {
  it("shows an empty state that leads to loading a scenario", async () => {
    const onLoad = vi.fn();
    render(<Overview history={[]} health="up" onOpenRun={() => {}} onLoad={onLoad} onAllRuns={() => {}} />);
    expect(screen.getByRole("heading", { name: "No runs yet" })).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Load a scenario" }));
    expect(onLoad).toHaveBeenCalledTimes(1);
  });

  it("counts only completed runs as reproduced and opens a run from the list", async () => {
    const onOpenRun = vi.fn();
    const history = [entry(), entry({ run_id: "run-2", state: "CANCELLED", outcome: undefined }), entry({ run_id: "run-3", outcome: "PASS", kept_ids: ["drop-payments-response"] })];
    const { container } = render(<Overview history={history} health="down" onOpenRun={onOpenRun} onLoad={() => {}} onAllRuns={() => {}} />);
    expect(screen.getByText("1 / 2")).toBeInTheDocument();
    expect(screen.getByText("1 of 2")).toBeInTheDocument();
    expect(screen.getByText("Unreachable")).toBeInTheDocument();
    const list = container.querySelector(".run-list") as HTMLElement;
    await userEvent.click(within(list).getAllByRole("button")[0]);
    expect(onOpenRun).toHaveBeenCalledWith(history[0]);
    expect(await violations(container)).toEqual([]);
  });
});

describe("<Runs/>", () => {
  it("filters by outcome and asks before clearing the history", async () => {
    recordRun(entry());
    const history = [entry(), entry({ run_id: "run-2", outcome: "PASS" })];
    const { container } = render(<Runs history={history} onOpenRun={() => {}} onLoad={() => {}} />);
    expect(container.querySelectorAll("tbody tr")).toHaveLength(2);
    await userEvent.click(screen.getByRole("button", { name: /^Pass/ }));
    expect(container.querySelectorAll("tbody tr")).toHaveLength(1);
    expect(await violations(container)).toEqual([]);

    await userEvent.click(screen.getByRole("button", { name: "Clear history" }));
    const dialog = screen.getByRole("dialog", { name: "Clear the run history?" });
    expect(within(dialog).getByRole("button", { name: "Keep" })).toHaveFocus();
    await userEvent.keyboard("{Escape}");
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(readHistory()).toHaveLength(1);

    await userEvent.click(screen.getByRole("button", { name: "Clear history" }));
    await userEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Clear history" }));
    expect(readHistory()).toEqual([]);
  });
});

describe("<Scenarios/>", () => {
  it("lists the built-in examples and filters by text", async () => {
    const onLoad = vi.fn();
    const { container } = render(<Scenarios history={[]} onLoad={onLoad} onOpenScenario={() => {}} />);
    expect(container.querySelectorAll(".scenario-card").length).toBeGreaterThanOrEqual(2);
    await userEvent.type(screen.getByRole("searchbox", { name: "Filter scenarios" }), "multi-fault");
    expect(container.querySelectorAll(".scenario-card")).toHaveLength(1);
    await userEvent.click(screen.getByRole("button", { name: "Open multi-fault-demo" }));
    expect(onLoad).toHaveBeenCalledWith("multi-fault");
    expect(await violations(container)).toEqual([]);
  });
});
