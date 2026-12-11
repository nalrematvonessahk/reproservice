// @vitest-environment jsdom
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import TopBar from "./TopBar";
import RunAlerts from "./RunAlerts";
import DetailPane from "./DetailPane";
import { run, scenarioFixture } from "../fixtures";

describe("run controls", () => {
  it("offers Cancel run while a run is active", async () => {
    const onCancel = vi.fn();
    render(<TopBar scenario={scenarioFixture} versionId="ver-1" run={run({ state: "RUNNING", outcome: undefined })} eventCount={0} locked onCancel={onCancel} onNewRun={() => {}} onRunAgain={() => {}} />);
    await userEvent.click(screen.getByRole("button", { name: "Cancel run" }));
    expect(onCancel).toHaveBeenCalledTimes(1);
  });

  it("announces an API error with its correlation id and a replay as a status", () => {
    render(<RunAlerts notice="replayed" error={{ code: "STAND_BUSY", message: "busy", correlation_id: "corr-7" }} />);
    expect(screen.getByRole("alert")).toHaveTextContent("STAND_BUSY");
    expect(screen.getByRole("alert")).toHaveTextContent("corr-7");
    expect(screen.getByRole("status")).toHaveTextContent("replayed");
  });

  it("toggles the raw run JSON as a focusable labelled region", async () => {
    render(<DetailPane event={null} events={[]} scenario={scenarioFixture} run={run()} onSelect={() => {}} />);
    await userEvent.click(screen.getByRole("button", { name: "Show raw run JSON" }));
    const region = screen.getByRole("region", { name: "Raw run JSON" });
    expect(region).toHaveAttribute("tabindex", "0");
    expect(region).toHaveTextContent("run-1");
    await userEvent.click(screen.getByRole("button", { name: "Hide raw run JSON" }));
    expect(screen.queryByRole("region", { name: "Raw run JSON" })).toBeNull();
  });
});
