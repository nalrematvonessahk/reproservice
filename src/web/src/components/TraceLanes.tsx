import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import type { KeyboardEvent } from "react";
import type { Intervention, Outcome, RunEvent } from "../types";
import { buildLaneModel, markOrder } from "../lanes";
import type { LaneMark, LaneModel } from "../lanes";

interface Props {
  events: RunEvent[];
  interventions: Intervention[];
  selectedId: string | null;
  onSelect: (eventId: string) => void;
  hoveredId?: string | null;
  onHover?: (eventId: string | null) => void;
  acceptedIds?: string[] | null;
  outcome?: Outcome;
  running?: boolean;
}

// Below this width the lanes scroll inside their own container instead of squeezing.
const MIN_WIDTH = 640;

// Measures the element the callback ref lands on, including when it is swapped (empty
// state to drawing), so the SVG is drawn 1:1 and its 1px strokes stay on the pixel grid.
function useWidth() {
  const [el, setEl] = useState<HTMLDivElement | null>(null);
  const [width, setWidth] = useState<number | undefined>(undefined);
  useLayoutEffect(() => {
    if (!el) return;
    const measure = () => {
      const w = el.clientWidth;
      if (w > 0) setWidth(Math.max(MIN_WIDTH, Math.floor(w)));
    };
    measure();
    if (typeof ResizeObserver === "undefined") return;
    const ro = new ResizeObserver(measure);
    ro.observe(el);
    return () => ro.disconnect();
  }, [el]);
  return { ref: setEl, width };
}

function Arrow({ x, yFrom, yTo, dashed, open }: { x: number; yFrom: number; yTo: number; dashed?: boolean; open?: boolean }) {
  const down = yTo > yFrom;
  const dir = down ? 1 : -1;
  // The head ends 1px short of the lane line; the stem ends where the head begins.
  const tip = yTo - dir;
  const base = tip - dir * 7;
  return (
    <>
      <line className={dashed ? "stem response" : "stem"} x1={x} y1={yFrom + dir * 3} x2={x} y2={open ? tip : base} />
      {!open && <path className="head" d={`M${x - 4} ${base} L${x} ${tip} L${x + 4} ${base} Z`} />}
      {!dashed && <circle className="origin" cx={x} cy={yFrom} r={2.5} />}
    </>
  );
}

function Cross({ x, y }: { x: number; y: number }) {
  return <path className="swallow" d={`M${x - 5} ${y - 5} L${x + 5} ${y + 5} M${x + 5} ${y - 5} L${x - 5} ${y + 5}`} />;
}

function MarkShape({ m }: { m: LaneMark }) {
  if (m.kind === "fault") {
    const top = Math.min(m.yFrom, m.yTo) + 4;
    const height = Math.abs(m.yTo - m.yFrom) - 8;
    const mid = top + height / 2;
    return (
      <>
        <rect className={m.removed ? "marker removed" : "marker"} x={m.x - 4} y={top} width={8} height={height} rx={2} />
        <text className="mark-text" x={m.labelSide === "left" ? m.x - 10 : m.x + 10} y={mid + 4} textAnchor={m.labelSide === "left" ? "end" : "start"}>
          {m.removed ? "not needed" : m.text}
        </text>
      </>
    );
  }
  const midY = (m.yFrom + m.yTo) / 2;
  return (
    <>
      {m.band && (
        <>
          <rect className={m.removed ? "band removed" : "band"} x={m.band.x} y={m.band.y} width={m.band.width} height={m.band.height} rx={2} />
          <text className="mark-text band-text" x={m.band.x + m.band.width / 2} y={m.band.y + m.band.height + 13} textAnchor="middle">
            {m.removed ? "delay not needed" : m.band.text}
          </text>
        </>
      )}
      {m.exchange ? (
        <>
          <Arrow x={m.x} yFrom={m.yTo} yTo={m.yFrom} />
          <Arrow x={m.returnX} yFrom={m.yFrom} yTo={m.yTo} dashed open={m.swallowed} />
          {m.swallowed && <Cross x={m.returnX} y={midY} />}
        </>
      ) : (
        <>
          <Arrow x={m.x} yFrom={m.yFrom} yTo={m.yTo} dashed={m.kind === "response"} open={m.swallowed} />
          {m.swallowed && <Cross x={m.x} y={midY} />}
        </>
      )}
    </>
  );
}

function Legend({ model, reduced }: { model: LaneModel; reduced: boolean }) {
  const has = (p: (m: LaneMark) => boolean) => model.marks.some(p);
  const items: { key: string; svg: JSX.Element; label: string }[] = [
    {
      key: "req",
      svg: (
        <>
          <line className="stem" x1="2" y1="7.5" x2="17" y2="7.5" />
          <path className="head" d="M17 4 L22 7.5 L17 11 Z" />
        </>
      ),
      label: "Request",
    },
    {
      key: "res",
      svg: (
        <>
          <line className="stem response" x1="4" y1="7.5" x2="22" y2="7.5" />
          <path className="head" d="M7 4 L2 7.5 L7 11 Z" />
        </>
      ),
      label: "Response",
    },
  ];
  if (has((m) => (m.kind === "fault" || !!m.band) && !m.removed)) {
    items.push({ key: "fault", svg: <rect className="marker" x="8" y="1" width="8" height="13" rx="2" />, label: "Injected fault" });
  }
  if (has((m) => m.swallowed)) {
    items.push({ key: "drop", svg: <Cross x={12} y={7.5} />, label: "Response swallowed" });
  }
  if (reduced && has((m) => m.removed)) {
    items.push({ key: "removed", svg: <rect className="marker removed" x="8" y="1" width="8" height="13" rx="2" />, label: "Removed by reduction" });
  }
  if (model.violation) {
    items.push({ key: "viol", svg: <path className="violation" d="M12 1 L19 14 L5 14 Z" />, label: "Invariant violated" });
  }
  return (
    <ul className="legend" aria-label="Legend">
      {items.map((it) => (
        <li key={it.key}>
          <svg width="24" height="15" viewBox="0 0 24 15" aria-hidden="true" focusable="false">
            {it.svg}
          </svg>
          {it.label}
        </li>
      ))}
    </ul>
  );
}

export default function TraceLanes({ events, interventions, selectedId, onSelect, hoveredId, onHover, acceptedIds, outcome, running }: Props) {
  const { ref, width } = useWidth();
  const model = useMemo(
    () => buildLaneModel(events, interventions, { acceptedIds, outcome, running, width }),
    [events, interventions, acceptedIds, outcome, running, width]
  );
  const order = useMemo(() => markOrder(model), [model]);
  const svgRef = useRef<SVGSVGElement>(null);
  // Roving tab stop: one mark is in the tab order, arrows move between the rest.
  const [focusId, setFocusId] = useState<string | null>(null);
  const tabStop = order.includes(selectedId ?? "") ? selectedId : focusId && order.includes(focusId) ? focusId : order[0] ?? null;
  const seen = useRef<Set<string>>(new Set());
  const fresh = new Set(running ? model.marks.map((m) => m.eventId).filter((id) => !seen.current.has(id)) : []);
  useEffect(() => {
    for (const m of model.marks) seen.current.add(m.eventId);
  }, [model]);

  function move(e: KeyboardEvent, id: string) {
    const i = order.indexOf(id);
    let next = -1;
    if (e.key === "ArrowRight" || e.key === "ArrowDown") next = Math.min(order.length - 1, i + 1);
    else if (e.key === "ArrowLeft" || e.key === "ArrowUp") next = Math.max(0, i - 1);
    else if (e.key === "Home") next = 0;
    else if (e.key === "End") next = order.length - 1;
    if (next < 0) return;
    e.preventDefault();
    const target = order[next];
    setFocusId(target);
    const nodes = svgRef.current?.querySelectorAll<SVGGElement>("[data-event]") ?? [];
    Array.from(nodes)
      .find((n) => n.getAttribute("data-event") === target)
      ?.focus();
  }

  if (events.length === 0) {
    return (
      <div ref={ref} className="lanes-block">
        <p className="lanes-empty">
          {running
            ? "Waiting for the proxy to record the first request."
            : "The lanes fill in as the proxy records events. Start a run to see which request each fault acted on."}
        </p>
      </div>
    );
  }

  const selectedMark = model.marks.find((m) => m.eventId === selectedId);
  const top = model.lanes.length > 0 ? model.lanes[0].y - 22 : 0;

  const label = (name: string) => (name.length > 13 ? `${name.slice(0, 12)}…` : name);

  return (
    <div className="lanes-block">
      {/* Service names stay pinned on the left when the lanes scroll sideways on a phone. */}
      <svg className="lane-labels" width={model.left - 14} height={model.height} aria-hidden="true" focusable="false">
        {model.lanes.map((l) => (
          <text key={l.name} className="lane-label" x={0} y={l.y + 4.5}>
            {label(l.name)}
          </text>
        ))}
      </svg>
      <div ref={ref} className="lanes-wrap">
        <svg
          ref={svgRef}
          className={`lanes${running ? " live" : ""}`}
          width={model.width}
          height={model.height}
          viewBox={`0 0 ${model.width} ${model.height}`}
          role="group"
          aria-label="Trace lanes: requests between services over time. Use the arrow keys to move between events."
        >
          {selectedMark && (
            <rect className="sel-col" x={Math.round(Math.min(selectedMark.x, selectedMark.returnX) - 12)} y={top} width={Math.round(Math.abs(selectedMark.returnX - selectedMark.x) + 24)} height={model.axisY - top} />
          )}
          {model.lanes.map((l) => (
            <g key={l.name}>
              <line className="lane" x1={model.left - 8} y1={l.y} x2={model.right + 44} y2={l.y} />
              <text className="lane-label" x={0} y={l.y + 4.5}>
                {label(l.name)}
                {l.name.length > 13 && <title>{l.name}</title>}
              </text>
            </g>
          ))}
          <line className="axis" x1={model.left - 8} y1={model.axisY} x2={model.right + 44} y2={model.axisY} />
          {model.ticks.map((t) => (
            <g key={t.t}>
              <line className="tick-line" x1={t.x} y1={model.axisY} x2={t.x} y2={model.axisY + 4} />
              <text className="tick" x={t.x} y={model.axisY + 17} textAnchor="middle">
                {t.t}
              </text>
            </g>
          ))}
          <text className="tick" x={model.right + 44} y={model.axisY + 17} textAnchor="end">
            ms
          </text>
          {model.breakX !== null && (
            <g className="break" aria-hidden="true">
              {[...model.lanes.map((l) => l.y), model.axisY].map((y) => (
                <g key={y}>
                  <rect className="break-gap" x={model.breakX! + 4} y={y - 4} width={8} height={8} />
                  <path className="break-mark" d={`M${model.breakX! + 2} ${y + 4} L${model.breakX! + 7} ${y - 4} M${model.breakX! + 9} ${y + 4} L${model.breakX! + 14} ${y - 4}`} />
                </g>
              ))}
            </g>
          )}
          {model.marks.map((m) => {
            const lo = Math.min(m.yFrom, m.yTo);
            const hi = Math.max(m.yFrom, m.yTo);
            const x0 = Math.min(m.x, m.returnX, m.band ? m.band.x : m.x) - 8;
            const x1 = Math.max(m.x, m.returnX) + 8;
            const selected = m.eventId === selectedId;
            const hovered = m.eventId === hoveredId;
            return (
              <g
                key={m.key}
                data-event={m.eventId}
                className={`ev ev-${m.kind}${selected ? " selected" : ""}${hovered ? " hover" : ""}${fresh.has(m.eventId) ? " fresh" : ""}`}
                tabIndex={m.eventId === tabStop ? 0 : -1}
                role="button"
                aria-label={m.aria}
                aria-pressed={selected}
                onClick={() => onSelect(m.eventId)}
                onFocus={() => setFocusId(m.eventId)}
                onMouseEnter={() => onHover?.(m.eventId)}
                onMouseLeave={() => onHover?.(null)}
                onKeyDown={(e) => {
                  if (e.key === "Enter" || e.key === " ") {
                    e.preventDefault();
                    onSelect(m.eventId);
                  } else move(e, m.eventId);
                }}
              >
                <rect className="hit" x={x0} y={lo - 6} width={x1 - x0} height={hi - lo + 12} rx={3} />
                <MarkShape m={m} />
              </g>
            );
          })}
          {model.violation && (
            <g className="violation-mark">
              <path
                className="violation"
                d={`M${model.violation.x} ${model.violation.y - 9} L${model.violation.x + 8} ${model.violation.y + 6} L${model.violation.x - 8} ${model.violation.y + 6} Z`}
              />
              <text className="violation-text" x={model.violation.x - 12} y={model.violation.y - 8} textAnchor="end">
                invariant violated
              </text>
            </g>
          )}
          {model.now && (
            <g>
              <line className="now" x1={model.now.x} y1={top} x2={model.now.x} y2={model.axisY} />
              <text className="tick now-text" x={model.now.x + 4} y={top + 8}>
                now
              </text>
            </g>
          )}
        </svg>
      </div>
      <Legend model={model} reduced={!!acceptedIds} />
    </div>
  );
}
