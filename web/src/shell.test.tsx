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
import type { ListRunsResponse } from "./api";
import type { Run } from "./types";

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
    render(<Overview history={[]} health="up" onOpenRun={() => {}} onLoad={onLoad} onAllRuns={() => {}} onGuide={() => {}} guideDisabled={false} />);
    expect(screen.getByRole("heading", { name: "No runs yet" })).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Load a scenario" }));
    expect(onLoad).toHaveBeenCalledTimes(1);
  });

  it("counts only completed runs as reproduced and opens a run from the list", async () => {
    const onOpenRun = vi.fn();
    const history = [entry(), entry({ run_id: "run-2", state: "CANCELLED", outcome: undefined }), entry({ run_id: "run-3", outcome: "PASS", kept_ids: ["drop-payments-response"] })];
    const { container } = render(<Overview history={history} health="down" onOpenRun={onOpenRun} onLoad={() => {}} onAllRuns={() => {}} onGuide={() => {}} guideDisabled={false} />);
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
  const unavailable = () => Promise.reject(new Error("controller down"));

  function serverRun(over: Partial<Run> = {}): Run {
    return {
      run_id: "run-srv",
      scenario_id: "elsewhere",
      version_id: "ver-srv",
      idempotency_key: "k",
      state: "COMPLETED",
      outcome: "PASS",
      active_intervention_ids: ["a", "b"],
      created_at: "2026-12-11T10:00:00Z",
      updated_at: "2026-12-11T10:00:02.5Z",
      ...over,
    };
  }

  it("lists the controller's runs, enriches the ones this browser recorded and pages on demand", async () => {
    const pages: Record<string, ListRunsResponse> = {
      "": {
        runs: [serverRun(), serverRun({ run_id: "run-1", scenario_id: scenarioFixture.id, outcome: "ORIGINAL_FAILURE" })],
        next_cursor: "run-1",
      },
      "run-1": { runs: [serverRun({ run_id: "run-old", state: "INFRA_ERROR", outcome: undefined })], next_cursor: "" },
    };
    const loadPage = vi.fn((after?: string) => Promise.resolve(pages[after ?? ""]));
    const onOpenRun = vi.fn();
    const onOpenServerRun = vi.fn();
    const { container } = render(
      <Runs history={[entry()]} onOpenRun={onOpenRun} onOpenServerRun={onOpenServerRun} onLoad={() => {}} loadPage={loadPage} />,
    );
    expect(await screen.findByText(/Runs on this controller/)).toBeInTheDocument();
    const rows = () => [...container.querySelectorAll("tbody tr")];
    expect(rows()).toHaveLength(2);
    // Not recorded here: faults as a plain count, duration from the controller's timestamps.
    expect(rows()[0].textContent).toContain("2 active");
    expect(rows()[0].textContent).toContain("2.5 s");
    // Recorded here: the browser's invariant is shown next to the controller's state.
    expect(rows()[1].textContent).toContain(scenarioFixture.invariant_id);

    await userEvent.click(screen.getByRole("button", { name: "Open run run-srv" }));
    expect(onOpenServerRun).toHaveBeenCalledWith(expect.objectContaining({ run_id: "run-srv" }));
    await userEvent.click(screen.getByRole("button", { name: "Open run run-1" }));
    expect(onOpenRun).toHaveBeenCalledWith(expect.objectContaining({ run_id: "run-1", scenario: scenarioFixture }));

    await userEvent.click(screen.getByRole("button", { name: "Load more runs" }));
    expect(loadPage).toHaveBeenLastCalledWith("run-1");
    expect(await screen.findByRole("button", { name: "Open run run-old" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Load more runs" })).toBeNull();
    expect(await violations(container)).toEqual([]);
  });

  it("filters by outcome and asks before clearing the history", async () => {
    recordRun(entry());
    const history = [entry(), entry({ run_id: "run-2", outcome: "PASS" })];
    const { container } = render(<Runs history={history} onOpenRun={() => {}} onLoad={() => {}} loadPage={unavailable} />);
    expect(await screen.findByText(/run list is unavailable \(controller down\)/)).toBeInTheDocument();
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
