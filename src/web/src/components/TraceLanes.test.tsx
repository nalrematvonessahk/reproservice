// @vitest-environment jsdom
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import TraceLanes from "./TraceLanes";
import { ev, scenarioFixture } from "../fixtures";

const events = [
  ev("e1", { phase: "request", monotonic_offset_ms: 1 }),
  ev("e2", { phase: "response", status_code: 200, monotonic_offset_ms: 5 }),
  ev("e3", { phase: "fault", result: "dropped", action_id: "drop-payments-response", parent_event_id: "e2", monotonic_offset_ms: 6 }),
];

describe("<TraceLanes/>", () => {
  it("shows an empty hint without events", () => {
    render(<TraceLanes events={[]} interventions={scenarioFixture.interventions} selectedId={null} onSelect={() => {}} />);
    expect(screen.getByText(/lanes fill in/i)).toBeInTheDocument();
  });

  it("selects an event from a focusable mark", async () => {
    const onSelect = vi.fn();
    render(<TraceLanes events={events} interventions={scenarioFixture.interventions} selectedId={null} onSelect={onSelect} />);
    const marks = screen.getAllByRole("button");
    expect(marks.length).toBeGreaterThan(0);
    await userEvent.click(marks[0]);
    expect(onSelect).toHaveBeenCalledTimes(1);
  });
});

describe("<TraceLanes/> keyboard", () => {
  it("keeps one mark in the tab order and moves focus with the arrow keys", async () => {
    render(<TraceLanes events={events} interventions={scenarioFixture.interventions} selectedId={null} onSelect={() => {}} />);
    const marks = screen.getAllByRole("button");
    expect(marks.filter((m) => m.getAttribute("tabindex") === "0")).toHaveLength(1);
    marks[0].focus();
    await userEvent.keyboard("{ArrowRight}");
    expect(document.activeElement).toBe(marks[1]);
    await userEvent.keyboard("{End}");
    expect(document.activeElement).toBe(marks[marks.length - 1]);
    await userEvent.keyboard("{Home}");
    expect(document.activeElement).toBe(marks[0]);
  });

  it("reports hover so the table can highlight the same event", async () => {
    const onHover = vi.fn();
    render(<TraceLanes events={events} interventions={scenarioFixture.interventions} selectedId={null} onSelect={() => {}} onHover={onHover} />);
    await userEvent.hover(screen.getAllByRole("button")[0]);
    expect(onHover).toHaveBeenCalledWith("e1");
  });

  it("explains its marks in a legend", () => {
    render(<TraceLanes events={events} interventions={scenarioFixture.interventions} selectedId={null} onSelect={() => {}} outcome="ORIGINAL_FAILURE" />);
    const legend = screen.getByRole("list", { name: "Legend" });
    expect(legend).toHaveTextContent("Injected fault");
    expect(legend).toHaveTextContent("Invariant violated");
  });
});
