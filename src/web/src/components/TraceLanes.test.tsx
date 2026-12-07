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
