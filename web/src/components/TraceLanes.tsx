import { useMemo } from "react";
import type { Intervention, Outcome, RunEvent } from "../types";
import { buildLaneModel } from "../lanes";
import type { LaneMark } from "../lanes";
import { getLang, t } from "../i18n";

interface Props {
  events: RunEvent[];
  interventions: Intervention[];
  selectedId: string | null;
  onSelect: (eventId: string) => void;
  acceptedIds?: string[] | null;
  outcome?: Outcome;
  running?: boolean;
}

function MarkShape({ m }: { m: LaneMark }) {
  const mid = (m.yFrom + m.yTo) / 2;
  if (m.kind === "fault") {
    const top = Math.min(m.yFrom, m.yTo) - 2;
    const height = Math.abs(m.yTo - m.yFrom) + 4;
    return (
      <>
        <rect
          className={m.removed ? "marker removed" : "marker"}
          x={m.x - 9}
          y={top}
          width={18}
          height={height}
          rx={2}
        />
        {m.crossed && <path className="cross" d={`M${m.x - 5} ${mid - 5} L${m.x + 5} ${mid + 5} M${m.x + 5} ${mid - 5} L${m.x - 5} ${mid + 5}`} />}
        <text className="mark-text" x={m.x + 14} y={mid + 4}>
          {m.text}
        </text>
      </>
    );
  }
  const down = m.yTo > m.yFrom;
  const tip = m.yTo + (down ? -2 : 2);
  const wing = down ? -7 : 7;
  return (
    <>
      {m.band && (
        <>
          <rect className={m.removed ? "band removed" : "band"} x={m.band.x} y={m.band.y} width={m.band.width} height={m.band.height} />
          <text className="mark-text" x={m.band.x + m.band.width / 2} y={m.band.y + m.band.height + 12} textAnchor="middle">
            {m.removed ? t("delay not needed") : m.band.text}
          </text>
        </>
      )}
      <line
        className={m.kind === "response" ? "stem response" : "stem"}
        x1={m.x}
        y1={m.yFrom}
        x2={m.x}
        y2={tip + (down ? -3 : 3)}
      />
      <path className="head" d={`M${m.x - 4} ${tip + wing} L${m.x} ${tip} L${m.x + 4} ${tip + wing} Z`} />
      <circle className="origin" cx={m.x} cy={m.yFrom} r={3} />
    </>
  );
}

export default function TraceLanes({ events, interventions, selectedId, onSelect, acceptedIds, outcome, running }: Props) {
  const lang = getLang(); // the model holds translated texts
  const model = useMemo(
    () => buildLaneModel(events, interventions, { acceptedIds, outcome, running }),
    [events, interventions, acceptedIds, outcome, running, lang]
  );

  if (events.length === 0) {
    return (
      <p className="muted lanes-empty">
        {t("The lanes fill in as the proxy records events. Start a run to see which request each fault acted on.")}
      </p>
    );
  }

  return (
    <div className="lanes-wrap" data-guide="lanes" tabIndex={-1}>
      <svg
        className="lanes"
        viewBox={`0 0 ${model.width} ${model.height}`}
        role="group"
        aria-label={t("Trace lanes: requests between services over time")}
      >
        {model.lanes.map((l) => (
          <g key={l.name}>
            <line className="lane" x1={90} y1={l.y} x2={736} y2={l.y} />
            <text className="lane-label" x={0} y={l.y + 4}>
              {l.name}
            </text>
          </g>
        ))}
        <line className="axis" x1={96} y1={model.axisY} x2={736} y2={model.axisY} />
        {model.ticks.map((t) => (
          <g key={t.t}>
            <line className="tick-line" x1={t.x} y1={model.axisY} x2={t.x} y2={model.axisY + 4} />
            <text className="tick" x={t.x} y={model.axisY + 16} textAnchor="middle">
              {t.t}
            </text>
          </g>
        ))}
        <text className="tick" x={736} y={model.axisY - 6} textAnchor="end">
          {t("ms")}
        </text>
        {model.breakX !== null && (
          <path className="tick-line" d={`M${model.breakX - 4} ${model.axisY + 3} l4 -6 M${model.breakX} ${model.axisY + 3} l4 -6`} />
        )}
        {model.marks.map((m) => {
          const top = Math.min(m.yFrom, m.yTo) - 10;
          const height = Math.abs(m.yTo - m.yFrom) + 20;
          const selected = m.eventId === selectedId;
          return (
            <g
              key={m.key}
              className={`ev${selected ? " selected" : ""}`}
              tabIndex={0}
              role="button"
              aria-label={m.aria}
              aria-pressed={selected}
              onClick={() => onSelect(m.eventId)}
              onKeyDown={(e) => {
                if (e.key === "Enter" || e.key === " ") {
                  e.preventDefault();
                  onSelect(m.eventId);
                }
              }}
            >
              <rect className="hit" x={m.x - 11} y={top} width={22} height={height} />
              <MarkShape m={m} />
            </g>
          );
        })}
        {model.violation && (
          <g>
            <path
              className="violation"
              d={`M${model.violation.x} ${model.violation.y - 8} L${model.violation.x + 7} ${model.violation.y + 5} L${model.violation.x - 7} ${model.violation.y + 5} Z`}
            />
            <text className="violation-text" x={model.violation.x + 10} y={model.violation.y - 12} textAnchor="end">
              {t("invariant violated")}
            </text>
          </g>
        )}
        {model.now && (
          <g>
            <line className="now" x1={model.now.x} y1={10} x2={model.now.x} y2={model.axisY} />
            <text className="tick" x={model.now.x + 4} y={14}>
              {t("now")}
            </text>
          </g>
        )}
      </svg>
    </div>
  );
}
