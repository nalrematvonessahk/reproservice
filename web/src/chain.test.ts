import { describe, expect, it } from "vitest";
import { actionLabel, buildCauseChain } from "./chain";
import { ev, run, scenarioFixture } from "./fixtures";

const events = [
  ev("e1", { phase: "request", attempt: 1, monotonic_offset_ms: 10 }),
  ev("e2", { phase: "response", attempt: 1, status_code: 200, monotonic_offset_ms: 20 }),
  ev("e3", { phase: "fault", result: "dropped", attempt: 1, action_id: "drop-payments-response", parent_event_id: "e2", monotonic_offset_ms: 20 }),
  ev("e4", { phase: "request", attempt: 2, monotonic_offset_ms: 1000 }),
  ev("e5", { target: "inventory", normalized_path: "/reserve", phase: "request", attempt: 2, monotonic_offset_ms: 1100 }),
];
const failed = run({ outcome: "ORIGINAL_FAILURE" });
const chain = (id: string, r = failed) =>
  buildCauseChain(events.find((e) => e.event_id === id) ?? null, events, scenarioFixture.interventions, r, "payment_exactly_once");

describe("buildCauseChain", () => {
  it("goes from the fault to the swallowed response, the later attempt and the outcome", () => {
    const steps = chain("e3");
    expect(steps.map((s) => s.kind)).toEqual(["fault", "response", "retry", "outcome"]);
    expect(steps[0].title).toBe("Drop response after success on orders to payments");
    expect(steps[1].title).toBe("200 response from payments never reached orders");
    expect(steps[2].eventId).toBe("e4");
    expect(steps[3]).toMatchObject({ breach: true, title: "Invariant payment_exactly_once violated" });
  });

  it("starts from the fault when the swallowed response is selected", () => {
    expect(chain("e2")[0].eventId).toBe("e3");
  });

  it("does not link attempts of other calls", () => {
    expect(chain("e3").some((s) => s.eventId === "e5")).toBe(false);
  });

  it("stops where the data stops: no outcome while the run is still going", () => {
    const steps = chain("e3", run({ state: "RUNNING", outcome: undefined }));
    expect(steps.map((s) => s.kind)).toEqual(["fault", "response", "retry"]);
  });

  it("reports a held invariant without a breach flag", () => {
    const last = chain("e3", run({ outcome: "PASS" })).pop()!;
    expect(last.title).toBe("Invariant payment_exactly_once held");
    expect(last.breach).toBeUndefined();
  });

  it("is empty for an event no fault acted on and for no selection", () => {
    expect(chain("e1")).toEqual([]);
    expect(chain("missing")).toEqual([]);
  });
});

describe("actionLabel", () => {
  it("names every action type in plain words", () => {
    expect(actionLabel(scenarioFixture.interventions[0])).toBe("Drop response after success");
    expect(actionLabel(scenarioFixture.interventions[1])).toBe("Delay 200 ms");
    expect(actionLabel({ ...scenarioFixture.interventions[0], action: { type: "http_error", status_code: 503 } })).toBe("Return HTTP 503");
    expect(actionLabel(undefined)).toBe("Injected fault");
  });
});

describe("buildCauseChain on proxy data without request events", () => {
  const real = [
    ev("p1", { status_code: 200, monotonic_offset_ms: 22260 }),
    ev("p2", { phase: "fault", result: "dropped", action_id: "drop-payments-response", parent_event_id: "p1", status_code: 200, monotonic_offset_ms: 22266 }),
    ev("p3", { attempt: 2, status_code: 200, monotonic_offset_ms: 22271 }),
  ];

  it("shows the retry and counts time from the first event", () => {
    const steps = buildCauseChain(real[1], real, scenarioFixture.interventions, failed, "payment_exactly_once");
    expect(steps.map((s) => s.kind)).toEqual(["fault", "response", "retry", "outcome"]);
    expect(steps[2].eventId).toBe("p3");
    expect(steps[0].ref).toBe("p2 at 6 ms");
  });

  it("builds no chain for a held request, because the fault was not applied", () => {
    const held = ev("h1", { target: "inventory", result: "held", action_id: "delay-inventory", status_code: 200 });
    expect(buildCauseChain(held, [held], scenarioFixture.interventions, failed, "payment_exactly_once")).toEqual([]);
  });
});
