import type { Intervention, Outcome, RunEvent } from "./types";
import { statusText } from "./grpc";
import { t as tr } from "./i18n";

export const LANE_WIDTH = 760;
export const LANE_LEFT = 96;
export const LANE_RIGHT = 736;
const LANE_TOP = 36;
const LANE_GAP = 56;
const DENSE_SHARE = 0.55;
const NUDGE_PX = 6;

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

export function makeScale(offsets: number[], left = LANE_LEFT, right = LANE_RIGHT): LaneScale {
  const sorted = offsets
    .filter((o) => Number.isFinite(o))
    .map((o) => Math.max(0, o))
    .sort((a, b) => a - b);
  const max = Math.max(1, sorted[sorted.length - 1] ?? 1);
  const width = right - left;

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
      const denseTicks = ticksBetween(0, denseEnd, niceStep(denseEnd / 4));
      const tailStep = niceStep((max - denseEnd) / 3);
      const tailTicks = ticksBetween(denseEnd, max, tailStep).filter((t) => x(t) - x(denseEnd) > 24);
      const ticks = Array.from(new Set([...denseTicks, ...tailTicks])).sort((a, b) => a - b);
      return { x, ticks, breakAt: denseEnd, max };
    }
  }

  const x = (t: number) => left + (Math.min(Math.max(t, 0), max) / max) * width;
  return { x, ticks: ticksBetween(0, max, niceStep(max / 6)), breakAt: null, max };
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
}

export interface LaneModel {
  width: number;
  height: number;
  axisY: number;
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
}

function describe(e: RunEvent, at: number): string {
  const p = { id: e.event_id, at, phase: e.phase, result: e.result, source: e.source, target: e.target, method: e.method, path: e.normalized_path };
  return tr("{id}, {at} ms, {phase} {result}, {source} to {target} {method} {path}", p);
}

export function buildLaneModel(events: RunEvent[], interventions: Intervention[], opts: LaneOptions = {}): LaneModel {
  const names = laneOrder(events);
  const lanes = names.map((name, i) => ({ name, y: LANE_TOP + i * LANE_GAP }));
  const yOf = (name: string) => lanes.find((l) => l.name === name)?.y ?? LANE_TOP;
  const byAction = new Map(interventions.map((iv) => [iv.id, iv]));
  const byId = new Map(events.map((e) => [e.event_id, e]));

  const start = runStart(events);
  const at = (e: RunEvent) => e.monotonic_offset_ms - start;

  const reach: number[] = [];
  for (const e of events) {
    reach.push(at(e));
    const iv = e.action_id ? byAction.get(e.action_id) : undefined;
    if (e.result === "faulted" && iv?.action.type === "delay") reach.push(at(e) + (iv.action.delay_ms ?? 0));
  }
  const scale = makeScale(reach);

  const used = new Map<number, number>();
  const marks: LaneMark[] = [];
  for (const e of events) {
    const iv = e.action_id ? byAction.get(e.action_id) : undefined;
    const removed = !!e.action_id && !!opts.acceptedIds && !opts.acceptedIds.includes(e.action_id);
    const baseX = scale.x(at(e));
    const bucket = Math.round(baseX / 8);
    const n = used.get(bucket) ?? 0;
    used.set(bucket, n + 1);
    const x = baseX + n * NUDGE_PX;
    const ySource = yOf(e.source);
    const yTarget = yOf(e.target);

    let band: LaneBand | null = null;
    let text = "";
    if (e.result === "faulted" && iv?.action.type === "delay") {
      const endX = scale.x(at(e) + (iv.action.delay_ms ?? 0));
      band = { x: baseX, width: Math.max(8, endX - baseX), y: yTarget - 9, height: 18, text: tr("+{n} ms delay", { n: iv.action.delay_ms ?? 0 }) };
    }

    const kind: MarkKind = e.phase === "fault" ? "fault" : e.phase === "response" ? "response" : "request";
    const dropped = e.phase === "fault" && e.result === "dropped";
    if (kind === "fault") {
      const parent = e.parent_event_id ? byId.get(e.parent_event_id) : undefined;
      const status = statusText(parent ?? e) || statusText(e);
      text = dropped ? tr("{status} dropped", { status }).trim() : status || e.result;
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
    });
  }

  const lastY = lanes.length > 0 ? lanes[lanes.length - 1].y : LANE_TOP;
  const axisY = lastY + 36;
  const maxX = Math.min(LANE_RIGHT, scale.x(scale.max));
  return {
    width: LANE_WIDTH,
    height: axisY + 24,
    axisY,
    lanes,
    marks,
    ticks: scale.ticks.map((t) => ({ t, x: scale.x(t) })),
    breakX: scale.breakAt === null ? null : scale.x(scale.breakAt),
    violation: opts.outcome === "ORIGINAL_FAILURE" && lanes.length > 0 ? { x: Math.min(LANE_RIGHT, maxX + 16), y: lanes[0].y } : null,
    now: opts.running && events.length > 0 ? { x: Math.min(LANE_RIGHT, maxX + 10) } : null,
  };
}
