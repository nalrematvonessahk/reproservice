// @vitest-environment jsdom
import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import Headline from "./Headline";
import { run, scenarioFixture } from "../fixtures";
import type { Run } from "../types";

function setup(r: Run, eventCount = 2) {
  render(<Headline scenario={scenarioFixture} run={r} eventCount={eventCount} activeCount={2} locked={false} onRunAgain={() => {}} />);
}

describe("<Headline/>", () => {
  it("says a fault was never applied without claiming faults were applied", () => {
    setup(run({ outcome: "INAPPLICABLE", stop_reason: "intervention delay-inventory was not applied" }));
    expect(screen.getByRole("heading", { name: "A fault was never applied" })).toBeInTheDocument();
    expect(screen.getByText(/depends on did not execute first/)).toBeInTheDocument();
    expect(screen.queryByText(/faults applied/)).toBeNull();
    expect(screen.getByText(/with 2 faults selected/)).toBeInTheDocument();
  });

  it("shows the stop reason of a finished run", () => {
    setup(run({ outcome: "OTHER_FAILURE", stop_reason: "unexpected status 502" }));
    expect(screen.getByText("unexpected status 502")).toBeInTheDocument();
  });

  it("explains the outcome of a finished run", () => {
    setup(run({ outcome: "ORIGINAL_FAILURE" }));
    expect(screen.getByText(/This is the bug you configured/)).toBeInTheDocument();
  });

  it("does not say nothing was tested when the run recorded events before the stand failed", () => {
    setup(run({ state: "INFRA_ERROR", outcome: undefined }), 3);
    expect(screen.queryByText(/nothing was tested/)).toBeNull();
    expect(screen.getByRole("heading", { name: "The stand failed, so there is no verdict" })).toBeInTheDocument();
  });

  it("says nothing was tested when no event was recorded", () => {
    setup(run({ state: "INFRA_ERROR", outcome: undefined }), 0);
    expect(screen.getByRole("heading", { name: "The stand did not start, so nothing was tested" })).toBeInTheDocument();
  });
});
