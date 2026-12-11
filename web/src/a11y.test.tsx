// @vitest-environment jsdom
import { readFileSync } from "node:fs";
import axe from "axe-core";
import { render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import App from "./App";
import EventTimeline from "./components/EventTimeline";
import EnvironmentMismatch from "./components/EnvironmentMismatch";
import ExportPanel from "./components/ExportPanel";
import ReductionPanel from "./components/ReductionPanel";
import DetailPane from "./components/DetailPane";
import FaultsPane from "./components/FaultsPane";
import Headline from "./components/Headline";
import RunAlerts from "./components/RunAlerts";
import StepStrip from "./components/StepStrip";
import TopBar from "./components/TopBar";
import TraceLanes from "./components/TraceLanes";
import { ev, run, scenarioFixture } from "./fixtures";
import type { ReduceResult } from "./types";

async function violations(node: Element) {
  const result = await axe.run(node, {
    rules: { "color-contrast": { enabled: false }, region: { enabled: false } },
  });
  return result.violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(" ")).join(", ")}`);
}

const reduction: ReduceResult = {
  reduction_id: "r1",
  algorithm: "ddmin",
  accepted_intervention_ids: ["drop-payments-response"],
  runs_used: 7,
  stop_reason: "minimal",
  unstable: false,
  confirmed: true,
  one_minimal: true,
  max_runs: 100,
  confirmation_runs: 3,
};

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("page structure", () => {
  it("declares the page language as English", () => {
    const html = readFileSync("index.html", "utf8");
    expect(html).toMatch(/<html lang="en">/);
  });

  it("has one level-one heading, a labelled controller note, main and footer landmarks", () => {
    render(<App />);
    expect(screen.getAllByRole("heading", { level: 1 })).toHaveLength(1);
    expect(screen.getByRole("heading", { level: 1 })).toHaveTextContent("ReproService");
    expect(screen.getByRole("complementary", { name: "Controller address" })).toBeInTheDocument();
    expect(screen.getByRole("main")).toBeInTheDocument();
    expect(screen.getByRole("contentinfo")).toBeInTheDocument();
    expect(screen.getByRole("banner")).toBeInTheDocument();
  });
});

describe("axe-core", () => {
  it("finds no violations in the empty page", async () => {
    const { container } = render(<App />);
    expect(await violations(container)).toEqual([]);
  });

  it("finds no violations in the faults pane with a reduction applied", async () => {
    const { container } = render(
      <FaultsPane
        scenario={scenarioFixture}
        activeIds={new Set(["drop-payments-response"])}
        onToggleIntervention={() => {}}
        idempotencyKey="k"
        onIdempotencyKeyChange={() => {}}
        onStart={() => {}}
        starting={false}
        run={run({ outcome: "ORIGINAL_FAILURE" })}
        reduction={reduction}
        locked={false}
        onLoadAnother={() => {}}
      />
    );
    expect(await violations(container)).toEqual([]);
  });

  it("finds no violations in the top bar, steps, headline and alerts of a finished run", async () => {
    const finished = run({ outcome: "ORIGINAL_FAILURE" });
    const { container } = render(
      <>
        <TopBar scenario={scenarioFixture} versionId="ver-1" run={finished} eventCount={3} locked={false} onCancel={() => {}} onNewRun={() => {}} onRunAgain={() => {}} />
        <StepStrip step={0} available={[true, true, true, true]} onStep={() => {}} />
        <RunAlerts notice="replay" error={{ code: "STAND_BUSY", message: "busy", correlation_id: "c" }} />
        <Headline scenario={scenarioFixture} run={finished} eventCount={3} activeCount={2} locked={false} onRunAgain={() => {}} />
      </>
    );
    expect(await violations(container)).toEqual([]);
  });

  it("finds no violations in the infra error block", async () => {
    const { container } = render(
      <Headline scenario={scenarioFixture} run={run({ state: "INFRA_ERROR", outcome: undefined, stop_reason: "health_check_failed" })} eventCount={0} activeCount={2} locked={false} onRunAgain={() => {}} />
    );
    expect(screen.getByRole("alert")).toHaveTextContent("The stand did not start, so nothing was tested");
    expect(await violations(container)).toEqual([]);
  });

  it("finds no violations in the trace lanes and the detail pane with a selected fault", async () => {
    const events = [
      ev("e1", { phase: "request", monotonic_offset_ms: 10 }),
      ev("e2", { phase: "response", status_code: 200, monotonic_offset_ms: 20 }),
      ev("e3", { phase: "fault", result: "dropped", action_id: "drop-payments-response", parent_event_id: "e2", monotonic_offset_ms: 20 }),
      ev("e4", { phase: "request", attempt: 2, monotonic_offset_ms: 1000 }),
    ];
    const finished = run({ outcome: "ORIGINAL_FAILURE" });
    const { container } = render(
      <>
        <TraceLanes events={events} interventions={scenarioFixture.interventions} selectedId="e3" onSelect={() => {}} outcome="ORIGINAL_FAILURE" />
        <EventTimeline events={events} scenario={scenarioFixture} selectedId="e3" onSelect={() => {}} />
        <DetailPane event={events[2]} events={events} scenario={scenarioFixture} run={finished} onSelect={() => {}} />
      </>
    );
    screen.getByRole("button", { name: "Show raw run JSON" }).click();
    expect(await violations(container)).toEqual([]);
  });

  it("finds no violations in the reduction panel with a result", async () => {
    const { container } = render(
      <ReductionPanel run={run({ outcome: "ORIGINAL_FAILURE" })} onReduce={() => {}} onCancel={() => {}} busy={false} result={reduction} totalFaults={2} error={null} />
    );
    expect(await violations(container)).toEqual([]);
  });

  it("finds no violations in the export panel with a preview", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async (_input: RequestInfo | URL) => new Response(JSON.stringify({ schema_version: 1, run: run(), events: [ev("e1")] }), { status: 200 }))
    );
    const { container } = render(<ExportPanel run={run()} scenario={scenarioFixture} reduction={reduction} />);
    screen.getByRole("button", { name: "Export JSON" }).click();
    await screen.findByRole("region", { name: "Export JSON preview" });
    expect(await violations(container)).toEqual([]);
  });
describe("environment mismatch", () => {
  it("has no axe violations with the table and the import action", async () => {
    const { container } = render(
      <EnvironmentMismatch
        onRepin={() => undefined}
        error={{
          code: "ENVIRONMENT_MISMATCH",
          message: "different environment",
          correlation_id: "c",
          mismatches: [{ field: "seed_hash", pinned: "a", actual: "" }],
        }}
      />
    );
    expect(await violations(container)).toEqual([]);
  });
});
});
