import { describe, expect, it } from "vitest";
import { LANE_LEFT, LANE_RIGHT, buildLaneModel, laneOrder, makeScale, markOrder } from "./lanes";
import { ev, scenarioFixture } from "./fixtures";

describe("makeScale", () => {
  it("is linear and monotonic when the events are evenly spread", () => {
    const s = makeScale([0, 100, 200, 300]);
    expect(s.breakAt).toBeNull();
    expect(s.x(0)).toBe(LANE_LEFT);
    expect(s.x(300)).toBe(LANE_RIGHT);
    expect(s.x(150)).toBeGreaterThan(s.x(100));
  });

  it("gives the dense opening window most of the width and marks the break", () => {
    const s = makeScale([12, 15, 58, 58, 118, 1062, 1101]);
    expect(s.breakAt).toBe(118);
    expect(s.x(118) - LANE_LEFT).toBeGreaterThan((LANE_RIGHT - LANE_LEFT) * 0.5);
    expect(s.x(1101)).toBe(LANE_RIGHT);
    expect(s.x(1000)).toBeGreaterThan(s.x(118));
  });

  it("keeps the scale continuous at the break and clamps outside the range", () => {
    const s = makeScale([10, 20, 30, 40, 5000]);
    const b = s.breakAt as number;
    expect(Math.abs(s.x(b + 1e-6) - s.x(b))).toBeLessThan(0.01);
    expect(s.x(-5)).toBe(LANE_LEFT);
    expect(s.x(99999)).toBe(LANE_RIGHT);
  });

  it("handles no events and a single instant", () => {
    expect(makeScale([]).max).toBe(1);
    expect(makeScale([0, 0]).x(0)).toBe(LANE_LEFT);
  });

  it("produces ticks that never decrease", () => {
    const t = makeScale([12, 15, 58, 58, 118, 1062, 1101]).ticks;
    expect(t).toEqual([...t].sort((a, b) => a - b));
    expect(t[0]).toBe(0);
  });

  it("never repeats a tick on a run that lasts a few milliseconds", () => {
    for (const offsets of [[0, 1, 2], [0, 0, 1], [0, 2], [0, 1, 3, 40]]) {
      const t = makeScale(offsets).ticks;
      expect(new Set(t).size).toBe(t.length);
    }
  });
});

describe("buildLaneModel", () => {
  const events = [
    ev("e1", { phase: "request", monotonic_offset_ms: 10 }),
    ev("e2", { phase: "response", status_code: 200, monotonic_offset_ms: 20 }),
    ev("e3", { phase: "fault", result: "dropped", action_id: "drop-payments-response", parent_event_id: "e2", monotonic_offset_ms: 20 }),
    ev("e4", { target: "inventory", phase: "response", result: "faulted", action_id: "delay-inventory", status_code: 200, monotonic_offset_ms: 30 }),
  ];

  it("creates one lane per service in order of first appearance", () => {
    expect(laneOrder(events)).toEqual(["orders", "payments", "inventory"]);
    const m = buildLaneModel(events, scenarioFixture.interventions);
    expect(m.lanes.map((l) => l.name)).toEqual(["orders", "payments", "inventory"]);
    expect(m.lanes[1].y).toBeGreaterThan(m.lanes[0].y);
  });

  it("draws requests forward and responses back", () => {
    const m = buildLaneModel(events, scenarioFixture.interventions);
    const req = m.marks.find((x) => x.eventId === "e1")!;
    const res = m.marks.find((x) => x.eventId === "e2")!;
    expect(req.yFrom).toBeLessThan(req.yTo);
    expect(res.yFrom).toBeGreaterThan(res.yTo);
  });

  it("crosses a dropped response and labels it with the swallowed status", () => {
    const m = buildLaneModel(events, scenarioFixture.interventions);
    const drop = m.marks.find((x) => x.eventId === "e3")!;
    expect(drop.dropped).toBe(true);
    expect(drop.crossed).toBe(true);
    expect(drop.text).toBe("200 dropped");
  });

  it("widens a delay into a band as long as the delay", () => {
    const m = buildLaneModel(events, scenarioFixture.interventions);
    const delayed = m.marks.find((x) => x.eventId === "e4")!;
    expect(delayed.band).not.toBeNull();
    expect(delayed.band!.text).toBe("+200 ms delay");
    expect(delayed.band!.width).toBeGreaterThan(8);
  });

  it("marks faults that a reduction removed", () => {
    const m = buildLaneModel(events, scenarioFixture.interventions, { acceptedIds: ["drop-payments-response"] });
    expect(m.marks.find((x) => x.eventId === "e4")!.removed).toBe(true);
    expect(m.marks.find((x) => x.eventId === "e3")!.removed).toBe(false);
    expect(buildLaneModel(events, scenarioFixture.interventions).marks.every((x) => !x.removed)).toBe(true);
  });

  it("places the violation only for an original failure and the now line only while running", () => {
    expect(buildLaneModel(events, [], { outcome: "ORIGINAL_FAILURE" }).violation).not.toBeNull();
    expect(buildLaneModel(events, [], { outcome: "PASS" }).violation).toBeNull();
    expect(buildLaneModel(events, [], { running: true }).now).not.toBeNull();
    expect(buildLaneModel(events, [], {}).now).toBeNull();
  });

  it("keeps events that share an instant apart", () => {
    const m = buildLaneModel(
      [ev("a", { monotonic_offset_ms: 5 }), ev("b", { monotonic_offset_ms: 5 })],
      []
    );
    expect(m.marks[1].x).toBeGreaterThan(m.marks[0].x);
  });

  it("is empty without events", () => {
    const m = buildLaneModel([], []);
    expect(m.lanes).toEqual([]);
    expect(m.marks).toEqual([]);
  });
});

describe("run-relative time", () => {
  const late = [
    ev("a", { status_code: 200, monotonic_offset_ms: 600000 }),
    ev("b", { target: "inventory", result: "faulted", action_id: "delay-inventory", status_code: 200, monotonic_offset_ms: 600010 }),
    ev("c", { attempt: 2, status_code: 200, monotonic_offset_ms: 600020 }),
  ];

  it("measures the axis from the first event of the run, not from the proxy start", () => {
    const m = buildLaneModel(late, scenarioFixture.interventions);
    expect(m.marks[0].x).toBe(LANE_LEFT);
    expect(m.ticks[0].t).toBe(0);
    expect(Math.max(...m.ticks.map((t) => t.t))).toBeLessThan(1000);
    expect(m.marks[1].band!.width).toBeGreaterThan(100);
    expect(m.marks[0].aria).toContain(", 0 ms, ");
  });
});

describe("exchanges recorded by the proxy", () => {
  // The proxy writes one response event per exchange, at the moment the request reached it.
  const proxyEvents = [
    ev("r1", { status_code: 200, monotonic_offset_ms: 100 }),
    ev("f1", { phase: "fault", result: "dropped", action_id: "drop-payments-response", parent_event_id: "r1", monotonic_offset_ms: 106 }),
    ev("r2", { attempt: 2, status_code: 200, monotonic_offset_ms: 110 }),
  ];

  it("draws a response without its own request event as a request and a response", () => {
    const m = buildLaneModel(proxyEvents, scenarioFixture.interventions);
    const r2 = m.marks.find((x) => x.eventId === "r2")!;
    expect(r2.exchange).toBe(true);
    expect(r2.returnX).toBeGreaterThan(r2.x);
  });

  it("does not pair a response that has a request event", () => {
    const m = buildLaneModel(
      [ev("q", { phase: "request", monotonic_offset_ms: 1 }), ev("p", { status_code: 200, monotonic_offset_ms: 2 })],
      []
    );
    expect(m.marks.find((x) => x.eventId === "p")!.exchange).toBe(false);
  });

  it("marks the response a dropped fault swallowed, and only that one", () => {
    const m = buildLaneModel(proxyEvents, scenarioFixture.interventions);
    expect(m.marks.find((x) => x.eventId === "r1")!.swallowed).toBe(true);
    expect(m.marks.find((x) => x.eventId === "r2")!.swallowed).toBe(false);
  });

  it("orders marks by time for keyboard movement", () => {
    const m = buildLaneModel([...proxyEvents].reverse(), scenarioFixture.interventions);
    expect(markOrder(m)).toEqual(["r1", "f1", "r2"]);
  });

  it("snaps to the pixel grid when drawn at a measured width", () => {
    const m = buildLaneModel(proxyEvents, scenarioFixture.interventions, { width: 900 });
    expect(m.width).toBe(900);
    for (const mk of m.marks) expect(mk.x % 1).toBe(0.5);
    for (const l of m.lanes) expect(l.y % 1).toBe(0.5);
  });

  it("moves a fault label to the left when an arrow sits right of the marker", () => {
    const m = buildLaneModel(
      [
        ev("a", { status_code: 200, monotonic_offset_ms: 0 }),
        ev("f", { phase: "fault", result: "dropped", action_id: "drop-payments-response", parent_event_id: "a", monotonic_offset_ms: 50 }),
        ev("b", { attempt: 2, status_code: 200, monotonic_offset_ms: 53 }),
        ev("c", { attempt: 3, status_code: 200, monotonic_offset_ms: 100 }),
      ],
      scenarioFixture.interventions,
      { width: 700 }
    );
    expect(m.marks.find((x) => x.eventId === "f")!.labelSide).toBe("left");
  });
});
