import type { Intervention, Outcome, RunEvent } from "./types";

// Default drawing width. TraceLanes measures its container and passes the real width,
// so lines land on whole pixels; the defaults keep the pure model testable.
export const LANE_WIDTH = 760;
export const LANE_LEFT = 96;
export const LANE_RIGHT = 736;
const LANE_TOP = 40;
const LANE_GAP = 64;
const DENSE_SHARE = 0.6;
const NUDGE_PX = 7;
// Room right of the last event for the violation triangle and the "now" line.
const END_PAD = 52;

export interface LaneScale {
  x: (t: number) => number;
  ticks: number[];
  breakAt: number | null;
  max: number;
}

function niceStep(raw: number): number {
  if (!(raw > 0)) return 1;
  const p = Math.pow(10, Math.floor(Math.log10(raw)));
  const f = raw / p;
  const m = f <= 1 ? 1 : f <= 2 ? 2 : f <= 5 ? 5 : 10;
  return m * p;
}

// Offsets are whole milliseconds: a sub-millisecond step would round to repeated ticks.
function ticksBetween(from: number, to: number, step: number): number[] {
  const s = Math.max(1, step);
  const out = new Set<number>();
  for (let t = Math.ceil(from / s) * s; t <= to + 1e-9; t += s) out.add(Math.round(t));
  return [...out];
}

// Piecewise time scale: when the run has a dense opening window followed by a long
// quiet gap, the window gets most of the width and the rest is compressed after a break.
export function makeScale(offsets: number[], left = LANE_LEFT, right = LANE_RIGHT): LaneScale {
  const sorted = offsets
    .filter((o) => Number.isFinite(o))
    .map((o) => Math.max(0, o))
    .sort((a, b) => a - b);
  const max = Math.max(1, sorted[sorted.length - 1] ?? 1);
  const width = right - left;
  // Tick labels need about 40 px each.
  const maxTicks = Math.max(3, Math.floor(width / 64));

  if (sorted.length >= 3) {
    let gapAt = 0;
    let gap = 0;
    for (let i = 1; i < sorted.length; i++) {
      if (sorted[i] - sorted[i - 1] > gap) {
        gap = sorted[i] - sorted[i - 1];
        gapAt = i - 1;
      }
    }
    const denseEnd = sorted[gapAt];
    if (denseEnd > 0 && gap > max * 0.4 && max > denseEnd * 3) {
      const x = (t: number) => {
        const c = Math.min(Math.max(t, 0), max);
        if (c <= denseEnd) return left + (c / denseEnd) * width * DENSE_SHARE;
        return left + width * DENSE_SHARE + ((c - denseEnd) / (max - denseEnd)) * width * (1 - DENSE_SHARE);
      };
      const denseTicks = ticksBetween(0, denseEnd, niceStep(denseEnd / Math.max(2, Math.round(maxTicks * DENSE_SHARE))));
      const tailStep = niceStep((max - denseEnd) / Math.max(2, Math.round(maxTicks * (1 - DENSE_SHARE))));
      // Leave the break mark room: no tail tick right next to it.
      const tailTicks = ticksBetween(denseEnd, max, tailStep).filter((t) => x(t) - x(denseEnd) > 32);
      const ticks = Array.from(new Set([...denseTicks, ...tailTicks])).sort((a, b) => a - b);
      return { x, ticks, breakAt: denseEnd, max };
    }
  }

  const x = (t: number) => left + (Math.min(Math.max(t, 0), max) / max) * width;
  return { x, ticks: ticksBetween(0, max, niceStep(max / maxTicks)), breakAt: null, max };
}

export function runStart(events: RunEvent[]): number {
  const offsets = events.map((e) => e.monotonic_offset_ms).filter((o) => Number.isFinite(o));
  return offsets.length > 0 ? Math.min(...offsets) : 0;
}

export function laneOrder(events: RunEvent[]): string[] {
  const seen: string[] = [];
  for (const e of events) {
    for (const name of [e.source, e.target]) if (!seen.includes(name)) seen.push(name);
  }
  return seen;
}

export type MarkKind = "request" | "response" | "fault";

export interface LaneBand {
  x: number;
  width: number;
  y: number;
  height: number;
  text: string;
}

export interface LaneMark {
  key: string;
  eventId: string;
  kind: MarkKind;
  x: number;
  yFrom: number;
  yTo: number;
  removed: boolean;
  dropped: boolean;
  crossed: boolean;
  band: LaneBand | null;
  text: string;
  aria: string;
  // A response event with no request event of its own: the proxy records one event per
  // exchange, at the moment the request reached it. Drawn as a solid request arrow at x
  // plus the dashed response back at returnX.
  exchange: boolean;
  returnX: number;
  // A later fault event swallowed this response: it never reached the caller.
  swallowed: boolean;
  // Status code synthesised by an injected http_error (no upstream call happened).
  injected: boolean;
  // Which side of a fault marker its label goes, so it does not run into the next arrow.
  labelSide: "right" | "left";
  offsetMs: number;
}

export interface LaneModel {
  width: number;
  height: number;
  axisY: number;
  left: number;
  right: number;
  lanes: { name: string; y: number }[];
  marks: LaneMark[];
  ticks: { t: number; x: number }[];
  breakX: number | null;
  violation: { x: number; y: number } | null;
  now: { x: number } | null;
}

export interface LaneOptions {
  acceptedIds?: string[] | null;
  outcome?: Outcome;
  running?: boolean;
  width?: number;
}

function describe(e: RunEvent, at: number): string {
  return `${e.event_id}, ${at} ms, ${e.phase} ${e.result}, ${e.source} to ${e.target} ${e.method} ${e.normalized_path}`;
}

function callKey(e: RunEvent): string {
  return [e.logical_operation, e.source, e.target, e.method, e.normalized_path, e.attempt].join(" ");
}

export function buildLaneModel(events: RunEvent[], interventions: Intervention[], opts: LaneOptions = {}): LaneModel {
  const width = Math.max(320, Math.round(opts.width ?? LANE_WIDTH));
  const left = opts.width ? (width < 560 ? 84 : 112) : LANE_LEFT;
  const right = opts.width ? width - END_PAD - 8 : LANE_RIGHT;

  const names = laneOrder(events);
  const lanes = names.map((name, i) => ({ name, y: LANE_TOP + i * LANE_GAP + 0.5 }));
  const yOf = (name: string) => lanes.find((l) => l.name === name)?.y ?? LANE_TOP;
  const byAction = new Map(interventions.map((iv) => [iv.id, iv]));
  const byId = new Map(events.map((e) => [e.event_id, e]));
  const requested = new Set(events.filter((e) => e.phase === "request").map(callKey));
  const swallowedIds = new Set(
    events.filter((e) => e.phase === "fault" && e.result === "dropped" && e.parent_event_id).map((e) => e.parent_event_id as string)
  );

  const start = runStart(events);
  const at = (e: RunEvent) => e.monotonic_offset_ms - start;
  const delayOf = (e: RunEvent) => {
    const iv = e.action_id ? byAction.get(e.action_id) : undefined;
    return e.result === "faulted" && iv?.action.type === "delay" ? iv.action.delay_ms ?? 0 : 0;
  };

  const reach: number[] = [];
  for (const e of events) {
    reach.push(at(e));
    if (delayOf(e) > 0) reach.push(at(e) + delayOf(e));
  }
  const scale = makeScale(reach, left, right);
  // Snap to the pixel grid only when drawing at a measured width (1px strokes stay crisp).
  const px = (v: number) => (opts.width ? Math.round(v) + 0.5 : v);

  const used = new Map<number, number>();
  const marks: LaneMark[] = [];
  for (const e of events) {
    const iv = e.action_id ? byAction.get(e.action_id) : undefined;
    const removed = !!e.action_id && e.result !== "held" && !!opts.acceptedIds && !opts.acceptedIds.includes(e.action_id);
    const baseX = scale.x(at(e));
    const bucket = Math.round(baseX / 10);
    const n = used.get(bucket) ?? 0;
    used.set(bucket, n + 1);
    const ySource = yOf(e.source);
    const yTarget = yOf(e.target);
    const kind: MarkKind = e.phase === "fault" ? "fault" : e.phase === "response" ? "response" : "request";
    const exchange = kind === "response" && !requested.has(callKey(e));
    const injected = kind === "fault" && e.result === "faulted" && iv?.action.type === "http_error";

    let band: LaneBand | null = null;
    let x = px(baseX + n * NUDGE_PX);
    const delay = delayOf(e);
    if (delay > 0) {
      const endX = scale.x(at(e) + delay);
      band = { x: px(baseX), width: Math.max(8, Math.round(endX - baseX)), y: yTarget - 9, height: 18, text: `+${delay} ms delay` };
      // The proxy held the request for the delay and forwarded it afterwards.
      x = px(endX);
    }
    const returnX = exchange ? x + 6 : x;

    let text = "";
    const dropped = kind === "fault" && e.result === "dropped";
    if (kind === "fault") {
      const parent = e.parent_event_id ? byId.get(e.parent_event_id) : undefined;
      const status = parent?.status_code ?? e.status_code;
      text = dropped ? `${status ?? ""} dropped`.trim() : injected ? `${e.status_code ?? iv?.action.status_code ?? ""} injected`.trim() : status ? String(status) : e.result;
    }

    marks.push({
      key: e.event_id,
      eventId: e.event_id,
      kind,
      x,
      yFrom: kind === "response" ? yTarget : ySource,
      yTo: kind === "response" ? ySource : yTarget,
      removed,
      dropped,
      crossed: kind === "fault",
      band,
      text,
      aria: describe(e, at(e)),
      exchange,
      returnX,
      swallowed: swallowedIds.has(e.event_id),
      injected,
      offsetMs: at(e),
      labelSide: "right",
    });
  }

  // A label is about 7 px per character at 12 px; flip it left when the right is taken.
  for (const m of marks) {
    if (m.kind !== "fault" || !m.text) continue;
    const w = m.text.length * 7 + 12;
    const lo = Math.min(m.yFrom, m.yTo);
    const hi = Math.max(m.yFrom, m.yTo);
    const blocks = (a: number, b: number) =>
      marks.some((o) => {
        if (o === m) return false;
        const oLo = Math.min(o.yFrom, o.yTo);
        const oHi = Math.max(o.yFrom, o.yTo);
        if (oHi < lo || oLo > hi) return false;
        return [o.x, o.returnX].some((x) => x > a && x < b);
      });
    if (blocks(m.x + 4, m.x + w) && !blocks(m.x - w, m.x - 4)) m.labelSide = "left";
  }

  const lastY = lanes.length > 0 ? lanes[lanes.length - 1].y : LANE_TOP;
  const axisY = Math.round(lastY + 40) + 0.5;
  const maxX = Math.min(right, scale.x(scale.max));
  const ownerY = lanes.length > 0 ? lanes[0].y : LANE_TOP;
  return {
    width: opts.width ? width : LANE_WIDTH,
    height: axisY + 28,
    axisY,
    left,
    right,
    lanes,
    marks,
    ticks: scale.ticks.map((t) => ({ t, x: px(scale.x(t)) })),
    breakX: scale.breakAt === null ? null : px(scale.x(scale.breakAt)),
    violation: opts.outcome === "ORIGINAL_FAILURE" && lanes.length > 0 ? { x: Math.round(maxX + 30), y: ownerY } : null,
    now: opts.running && events.length > 0 ? { x: px(maxX + 16) } : null,
  };
}

// Marks in time order, for arrow-key movement on the lanes.
export function markOrder(model: LaneModel): string[] {
  return [...model.marks].sort((a, b) => a.offsetMs - b.offsetMs || a.x - b.x).map((m) => m.eventId);
}
