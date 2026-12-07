// @vitest-environment jsdom
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import EventTimeline from "./EventTimeline";
import { ev, scenarioFixture } from "../fixtures";

const events = [
  ev("e1", { phase: "request", monotonic_offset_ms: 1 }),
  ev("e2", { phase: "response", status_code: 200, monotonic_offset_ms: 5 }),
  ev("e3", { phase: "fault", result: "dropped", action_id: "drop-payments-response", parent_event_id: "e2", monotonic_offset_ms: 6 }),
  ev("e4", { target: "inventory", attempt: 2, phase: "response", status_code: 200, monotonic_offset_ms: 9 }),
];

function setup(over: Partial<Parameters<typeof EventTimeline>[0]> = {}) {
  const props = { events, scenario: scenarioFixture, selectedId: null as string | null, onSelect: vi.fn(), ...over };
  render(<EventTimeline {...props} />);
  return props;
}

describe("<EventTimeline/>", () => {
  it("shows an empty state without events", () => {
    setup({ events: [] });
    expect(screen.getByText(/No events yet/)).toBeInTheDocument();
  });

  it("lists every event as a table row and the visible count", () => {
    setup();
    expect(screen.getByText("Showing 4 of 4 event(s).")).toBeInTheDocument();
    expect(screen.getAllByRole("row")).toHaveLength(5);
    expect(screen.getByRole("button", { name: /fault\/dropped/ })).toBeInTheDocument();
  });

  it("filters by result and clears the filter", async () => {
    setup();
    await userEvent.selectOptions(screen.getByLabelText("Event result"), "dropped");
    expect(screen.getByText("Showing 1 of 4 event(s).")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Clear filters" }));
    expect(screen.getByText("Showing 4 of 4 event(s).")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Clear filters" })).toBeDisabled();
  });

  it("filters by service and tells when nothing matches", async () => {
    setup();
    await userEvent.selectOptions(screen.getByLabelText("Service"), "inventory");
    expect(screen.getByText("Showing 1 of 4 event(s).")).toBeInTheDocument();
    await userEvent.selectOptions(screen.getByLabelText("Event phase"), "fault");
    expect(screen.getByText("No events match the selected filters.")).toBeInTheDocument();
  });

  it("selects an event by clicking its row or its time button", async () => {
    const props = setup();
    await userEvent.click(screen.getByRole("button", { name: /fault\/dropped/ }));
    expect(props.onSelect).toHaveBeenCalledWith("e3");
    await userEvent.click(screen.getByText("attempt 2"));
    expect(props.onSelect).toHaveBeenLastCalledWith("e4");
  });

  it("lets the keyboard select an event", async () => {
    const props = setup();
    screen.getByRole("button", { name: /fault\/dropped/ }).focus();
    await userEvent.keyboard("{Enter}");
    expect(props.onSelect).toHaveBeenCalledWith("e3");
  });

  it("marks the selected row and shows the action id as a marker chip", () => {
    setup({ selectedId: "e3" });
    const row = screen.getByRole("button", { name: /fault\/dropped/ }).closest("tr") as HTMLElement;
    expect(row).toHaveClass("selected");
    expect(screen.getByRole("button", { name: /fault\/dropped/ })).toHaveAttribute("aria-pressed", "true");
    expect(within(row).getByText("drop-payments-response")).toHaveClass("mark");
  });

  it("shows an injected delay on the row that was held", () => {
    setup({
      events: [ev("d1", { phase: "response", result: "faulted", action_id: "delay-inventory", status_code: 200, monotonic_offset_ms: 210 })],
    });
    expect(screen.getByRole("button", { name: /response\/faulted/ }).closest("tr")).toHaveTextContent("delayed 200ms");
  });
});

describe("<EventTimeline/> on proxy data", () => {
  it("shows time since the first event of the run", () => {
    setup({ events: [ev("a", { monotonic_offset_ms: 600000 }), ev("b", { attempt: 2, monotonic_offset_ms: 600012 })] });
    expect(screen.getByText("12 ms")).toBeInTheDocument();
    expect(screen.queryByText("600012 ms")).toBeNull();
  });

  it("does not mark a held request as an injected fault", () => {
    setup({ events: [ev("h1", { target: "inventory", result: "held", action_id: "delay-inventory", status_code: 200 })] });
    const row = screen.getByRole("button", { name: /response\/held/ }).closest("tr") as HTMLElement;
    expect(row).toHaveTextContent("delay-inventory not applied");
    expect(row.querySelector(".mark")).toBeNull();
  });
});
