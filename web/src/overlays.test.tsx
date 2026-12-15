// @vitest-environment jsdom
import axe from "axe-core";
import { act, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import CommandPalette, { buildCommands, filterCommands } from "./components/CommandPalette";
import DetailPane from "./components/DetailPane";
import { ToastHost, clearToasts, showToast } from "./toast";
import type { HistoryEntry } from "./history";
import { scenarioFixture } from "./fixtures";

async function violations(node: Element) {
  const result = await axe.run(node, { rules: { "color-contrast": { enabled: false }, region: { enabled: false } } });
  return result.violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(" ")).join(", ")}`);
}

const run: HistoryEntry = {
  run_id: "run-42",
  version_id: "ver-1",
  scenario_id: scenarioFixture.id,
  invariant_id: scenarioFixture.invariant_id,
  state: "COMPLETED",
  outcome: "ORIGINAL_FAILURE",
  started_at: new Date().toISOString(),
  faults_total: 2,
  active_ids: [],
  scenario: scenarioFixture,
};

function handlers() {
  return { onNavigate: vi.fn(), onLoadExample: vi.fn(), onOpenRun: vi.fn(), onGuide: vi.fn(), onClose: vi.fn() };
}

afterEach(() => {
  vi.useRealTimers();
  act(() => clearToasts());
});

describe("command palette", () => {
  it("lists pages, examples and recent runs, and filters by every word", () => {
    const cmds = buildCommands({ history: [run], ...handlers() });
    expect(cmds.map((c) => c.group)).toEqual(expect.arrayContaining(["Go to", "Examples", "Recent runs"]));
    expect(filterCommands(cmds, "load multi").map((c) => c.label)).toEqual(["Load multi-fault-demo"]);
    expect(filterCommands(cmds, "   ")).toHaveLength(cmds.length);
    expect(filterCommands(cmds, "nothing-like-this")).toEqual([]);
  });

  it("moves with arrows, runs the active command on Enter and closes", async () => {
    const h = handlers();
    render(<CommandPalette history={[run]} {...h} />);
    const box = screen.getByRole("combobox");
    expect(box).toHaveFocus();
    await userEvent.type(box, "runs");
    // "Runs" page first, then the recent run (its group is "Recent runs").
    await userEvent.keyboard("{ArrowDown}{Enter}");
    expect(h.onClose).toHaveBeenCalled();
    expect(h.onOpenRun).toHaveBeenCalledWith(run);
  });

  it("closes on Escape and says when nothing matches", async () => {
    const h = handlers();
    render(<CommandPalette history={[]} {...h} />);
    await userEvent.type(screen.getByRole("combobox"), "zzz");
    expect(screen.getByText(/Nothing matches/)).toBeInTheDocument();
    await userEvent.keyboard("{Escape}");
    expect(h.onClose).toHaveBeenCalled();
  });

  it("has no axe violations", async () => {
    const { container } = render(<CommandPalette history={[run]} {...handlers()} />);
    expect(await violations(container)).toEqual([]);
  });
});

describe("toasts", () => {
  it("shows a toast with a word for its tone, dismisses on click and expires", async () => {
    vi.useFakeTimers();
    render(<ToastHost />);
    act(() => {
      showToast("success", "History cleared", "2 run(s) removed");
    });
    expect(screen.getByRole("status")).toHaveTextContent("Done: History cleared");
    act(() => {
      vi.advanceTimersByTime(6100);
    });
    expect(screen.queryByText("History cleared")).not.toBeInTheDocument();

    vi.useRealTimers();
    act(() => {
      showToast("error", "Could not copy");
    });
    await userEvent.click(screen.getByRole("button", { name: "Dismiss notification" }));
    expect(screen.queryByText("Could not copy")).not.toBeInTheDocument();
  });

  it("keeps at most three on screen", () => {
    render(<ToastHost />);
    act(() => {
      for (let i = 1; i <= 5; i++) showToast("info", `Toast ${i}`);
    });
    expect(screen.queryByText("Toast 2")).not.toBeInTheDocument();
    expect(screen.getByText("Toast 5")).toBeInTheDocument();
  });
});

describe("event detail sheet", () => {
  it("marks the pane open and closes from its button", async () => {
    const onClose = vi.fn();
    const { container } = render(
      <DetailPane event={null} events={[]} scenario={scenarioFixture} run={null} onSelect={() => {}} sheetOpen onCloseSheet={onClose} />
    );
    expect(container.querySelector(".detail")).toHaveClass("sheet-open");
    await userEvent.click(screen.getByRole("button", { name: "Close event detail" }));
    expect(onClose).toHaveBeenCalled();
  });
});
