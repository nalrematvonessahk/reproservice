import { useEffect, useMemo, useRef, useState } from "react";
import type { RunEvent, Scenario } from "../types";
import { NO_FILTER, distinct, filterEvents } from "../events";
import type { EventFilter } from "../events";
import { runStart } from "../lanes";
import { middle } from "../text";

interface Props {
  events: RunEvent[];
  scenario: Scenario | null;
  selectedId: string | null;
  onSelect: (eventId: string) => void;
  hoveredId?: string | null;
  onHover?: (eventId: string | null) => void;
}

export default function EventTimeline({ events, scenario, selectedId, onSelect, hoveredId, onHover }: Props) {
  const [filter, setFilter] = useState<EventFilter>(NO_FILTER);
  const services = useMemo(() => distinct(events.flatMap((e) => [e.source, e.target])), [events]);
  const phases = useMemo(() => distinct(events.map((e) => e.phase)), [events]);
  const results = useMemo(() => distinct(events.map((e) => e.result)), [events]);
  const visible = useMemo(() => filterEvents(events, filter), [events, filter]);
  const start = useMemo(() => runStart(events), [events]);
  const interventions = useMemo(() => new Map((scenario?.interventions ?? []).map((iv) => [iv.id, iv])), [scenario]);
  const scroller = useRef<HTMLDivElement>(null);

  // Keep the selected row in view inside the table when it was picked on the lanes.
  useEffect(() => {
    if (!selectedId || !scroller.current) return;
    const row = Array.from(scroller.current.querySelectorAll<HTMLTableRowElement>("tr[data-event]")).find(
      (r) => r.getAttribute("data-event") === selectedId
    );
    // Scroll the table's own container only; never move the page.
    const box = scroller.current;
    if (!row || box.scrollHeight <= box.clientHeight) return;
    const head = box.querySelector("thead")?.getBoundingClientRect().height ?? 0;
    const top = row.offsetTop - head;
    const bottom = row.offsetTop + row.offsetHeight;
    if (top < box.scrollTop) box.scrollTop = top;
    else if (bottom > box.scrollTop + box.clientHeight) box.scrollTop = bottom - box.clientHeight;
  }, [selectedId]);

  if (events.length === 0) {
    return (
      <section className="events-section" aria-labelledby="events-h">
        <div className="section-title">
          <h2 id="events-h">Events</h2>
        </div>
        <p className="hint">No events yet. Start a run to see the proxy's request, response and fault log here.</p>
      </section>
    );
  }

  const filtered = visible.length !== events.length;
  return (
    <section className="events-section" aria-labelledby="events-h">
      <div className="section-title">
        <h2 id="events-h">Events</h2>
        <p className="shown" aria-live="polite">
          Showing {visible.length} of {events.length} event(s).
        </p>
      </div>
      <div className="filters">
        <div>
          <label htmlFor="filter-service">Service</label>
          <select id="filter-service" value={filter.service} onChange={(e) => setFilter({ ...filter, service: e.target.value })}>
            <option value="">All services</option>
            {services.map((v) => (
              <option key={v} value={v}>
                {v}
              </option>
            ))}
          </select>
        </div>
        <div>
          <label htmlFor="filter-phase">Event phase</label>
          <select id="filter-phase" value={filter.phase} onChange={(e) => setFilter({ ...filter, phase: e.target.value })}>
            <option value="">All phases</option>
            {phases.map((v) => (
              <option key={v} value={v}>
                {v}
              </option>
            ))}
          </select>
        </div>
        <div>
          <label htmlFor="filter-result">Event result</label>
          <select id="filter-result" value={filter.result} onChange={(e) => setFilter({ ...filter, result: e.target.value })}>
            <option value="">All results</option>
            {results.map((v) => (
              <option key={v} value={v}>
                {v}
              </option>
            ))}
          </select>
        </div>
        <button className="ghost" onClick={() => setFilter(NO_FILTER)} disabled={!filtered}>
          Clear filters
        </button>
      </div>
      {visible.length === 0 && <p className="hint">No events match the selected filters.</p>}
      {visible.length > 0 && (
        <div className="events-scroll" ref={scroller}>
          <table className="events">
            <thead>
              <tr>
                <th scope="col" className="t">
                  Time
                </th>
                <th scope="col">Route</th>
                <th scope="col">Request</th>
                <th scope="col">Phase</th>
                <th scope="col">Result</th>
                <th scope="col" className="id-col">
                  Event
                </th>
              </tr>
            </thead>
            <tbody>
              {visible.map((ev) => {
                const iv = ev.action_id ? interventions.get(ev.action_id) : undefined;
                const delayed = ev.result === "faulted" && iv?.action.type === "delay";
                const selected = selectedId === ev.event_id;
                const hovered = hoveredId === ev.event_id;
                return (
                  <tr
                    key={ev.event_id}
                    data-event={ev.event_id}
                    className={`${selected ? "selected" : ""}${hovered ? " hover" : ""}`.trim() || undefined}
                    onClick={() => onSelect(ev.event_id)}
                    onMouseEnter={() => onHover?.(ev.event_id)}
                    onMouseLeave={() => onHover?.(null)}
                  >
                    <td className="t">
                      <button
                        className="event-row"
                        aria-pressed={selected}
                        aria-label={`${ev.phase}/${ev.result} at ${ev.monotonic_offset_ms - start} ms, ${ev.source} to ${ev.target} ${ev.method} ${ev.normalized_path}`}
                        onFocus={() => onHover?.(ev.event_id)}
                        onBlur={() => onHover?.(null)}
                      >
                        {ev.monotonic_offset_ms - start} ms
                      </button>
                    </td>
                    <td className="route">
                      {ev.source} → {ev.target}
                    </td>
                    <td className="req">
                      <span className="path">
                        {ev.method} {ev.normalized_path}
                      </span>{" "}
                      <span className="attempt">attempt {ev.attempt}</span>
                    </td>
                    <td className="phase">{ev.phase}</td>
                    <td className="result">
                      <span className={`res res-${ev.result}`}>{ev.phase === "fault" ? `fault: ${ev.result}` : ev.result}</span>
                      {ev.status_code ? <span className="num"> {ev.status_code}</span> : null}
                      {ev.action_id && ev.result !== "held" && <span className="mark chip">{ev.action_id}</span>}
                      {ev.action_id && ev.result === "held" && <span className="attempt"> {ev.action_id} not applied</span>}
                      {delayed && <span className="attempt"> delayed {iv?.action.delay_ms ?? 0}ms</span>}
                    </td>
                    <td className="id-col">
                      <code title={ev.event_id}>{middle(ev.event_id, 14)}</code>
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}
    </section>
  );
}
