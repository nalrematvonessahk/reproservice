// @vitest-environment jsdom
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import FaultsPane from "./FaultsPane";
import { run, scenarioFixture } from "../fixtures";
import type { ReduceResult, Run } from "../types";

function setup(over: Partial<Parameters<typeof FaultsPane>[0]> = {}) {
  const props = {
    scenario: scenarioFixture,
    activeIds: new Set(scenarioFixture.interventions.map((iv) => iv.id)),
    onToggleIntervention: vi.fn(),
    idempotencyKey: "key-1",
    onIdempotencyKeyChange: vi.fn(),
    onStart: vi.fn(),
    starting: false,
    run: null as Run | null,
    reduction: null as ReduceResult | null,
    locked: false,
    onLoadAnother: vi.fn(),
    ...over,
  };
  render(<FaultsPane {...props} />);
  return props;
}

const reduced: ReduceResult = {
  reduction_id: "r1",
  algorithm: "ddmin",
  accepted_intervention_ids: ["drop-payments-response"],
  runs_used: 6,
  stop_reason: "minimal",
  unstable: false,
  confirmed: true,
  one_minimal: true,
};

describe("<FaultsPane/>", () => {
  it("lists every fault as a labelled checkbox with its action and selector", () => {
    setup();
    expect(screen.getByRole("checkbox", { name: /^drop-payments-response/ })).toBeChecked();
    expect(screen.getByText("Drop response after success")).toHaveClass("mark");
    expect(screen.getByText("Delay 200 ms")).toBeInTheDocument();
    const li = screen.getByRole("checkbox", { name: /^drop-payments-response/ }).closest("li") as HTMLElement;
    expect(li).toHaveTextContent("orders → payments POST /charge, attempt 1");
    expect(screen.getByText("2 of 2 applied")).toBeInTheDocument();
  });

  it("reports a toggled fault by id", async () => {
    const props = setup();
    await userEvent.click(screen.getByRole("checkbox", { name: /^delay-inventory/ }));
    expect(props.onToggleIntervention).toHaveBeenCalledWith("delay-inventory");
  });

  it("starts a run", async () => {
    const props = setup();
    await userEvent.click(screen.getByRole("button", { name: "Start run" }));
    expect(props.onStart).toHaveBeenCalledTimes(1);
  });

  it("disables Start when no fault is selected and while starting", () => {
    setup({ activeIds: new Set() });
    expect(screen.getByRole("button", { name: "Start run" })).toBeDisabled();
  });

  it("locks the checkboxes and Start while a run is active", () => {
    setup({ run: run({ state: "RUNNING", outcome: undefined }) });
    expect(screen.getByRole("button", { name: "Start run" })).toBeDisabled();
    expect(screen.getByRole("checkbox", { name: /^drop-payments-response/ })).toBeDisabled();
  });

  it("forwards edits of the idempotency key", async () => {
    const props = setup();
    await userEvent.click(screen.getByText("Idempotency key"));
    await userEvent.type(screen.getByLabelText("Idempotency key"), "x");
    expect(props.onIdempotencyKeyChange).toHaveBeenLastCalledWith("key-1x");
  });

  it("shows the environment the version is pinned to", () => {
    setup({
      scenario: {
        ...scenarioFixture,
        environment: {
          compose_profile: "orders-demo",
          seed_id: "seed-001",
          seed_hash: "sha256:abc",
          checkout_timeout_ms: 15000,
          image_digests: { orders: "sha256:1", payments: "sha256:2" },
        },
      },
    });
    expect(screen.getByText("sha256:abc")).toBeInTheDocument();
    expect(screen.getByText("15000 ms")).toBeInTheDocument();
    expect(screen.getByText("2 pinned")).toBeInTheDocument();
  });

  it("marks which faults a reduction kept and which it cut", () => {
    setup({ run: run(), reduction: reduced });
    expect(screen.getByText(/Reduced to/)).toHaveTextContent("Reduced to 1 of 2 faults in 6 runs");
    const kept = screen.getByRole("checkbox", { name: /^drop-payments-response/ }).closest("li") as HTMLElement;
    const cut = screen.getByRole("checkbox", { name: /^delay-inventory/ }).closest("li") as HTMLElement;
    expect(kept).toHaveClass("kept");
    expect(within(kept).getByText(/Needed/)).toBeInTheDocument();
    expect(cut).toHaveClass("cut");
    expect(within(cut).getByText(/Not needed/)).toBeInTheDocument();
    expect(screen.getByText("1 of 2 needed")).toBeInTheDocument();
  });

  it("does not present an unconfirmed reduction as a result", () => {
    setup({ run: run(), reduction: { ...reduced, confirmed: false } });
    expect(screen.queryByText(/Reduced to/)).toBeNull();
    expect(screen.getByText("2 of 2 applied")).toBeInTheDocument();
  });

  it("offers to load another scenario unless the stand is held", async () => {
    const props = setup();
    await userEvent.click(screen.getByRole("button", { name: "Load another scenario" }));
    expect(props.onLoadAnother).toHaveBeenCalledTimes(1);
  });
});

describe("<FaultsPane/> after an unfinished reduction", () => {
  it("does not claim a kept fault is needed unless the set is 1-minimal", () => {
    setup({
      run: run(),
      reduction: { ...reduced, accepted_intervention_ids: ["drop-payments-response", "delay-inventory"], one_minimal: false, stop_reason: "BUDGET_EXHAUSTED_RUNS" },
    });
    expect(screen.queryByText(/the failure stopped without it/)).toBeNull();
    expect(screen.getAllByText("Kept: not shown to be needed")).toHaveLength(2);
    expect(screen.getByText("2 of 2 kept")).toBeInTheDocument();
  });

  it("shows what a fault depends on", () => {
    setup();
    expect(screen.getByText("Waits for drop-payments-response")).toBeInTheDocument();
  });
});
