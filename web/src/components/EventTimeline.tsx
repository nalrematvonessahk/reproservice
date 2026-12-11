import { useMemo, useState } from "react";
import type { RunEvent, Scenario } from "../types";
import { NO_FILTER, distinct, filterEvents } from "../events";
import type { EventFilter } from "../events";
import { runStart } from "../lanes";
import { statusText } from "../grpc";

interface Props {
  events: RunEvent[];
  scenario: Scenario | null;
  selectedId: string | null;
  onSelect: (eventId: string) => void;
}

export default function EventTimeline({ events, scenario, selectedId, onSelect }: Props) {
  const [filter, setFilter] = useState<EventFilter>(NO_FILTER);
  const services = useMemo(() => distinct(events.flatMap((e) => [e.source, e.target])), [events]);
  const phases = useMemo(() => distinct(events.map((e) => e.phase)), [events]);
  const results = useMemo(() => distinct(events.map((e) => e.result)), [events]);
  const visible = useMemo(() => filterEvents(events, filter), [events, filter]);
  const start = useMemo(() => runStart(events), [events]);
  const interventions = useMemo(() => new Map((scenario?.interventions ?? []).map((iv) => [iv.id, iv])), [scenario]);

  if (events.length === 0) {
    return (
      <section aria-labelledby="events-h">
        <div className="pane-title">
          <h2 id="events-h">Events</h2>
        </div>
        <p className="muted">No events yet. Start a run to see the proxy's request, response and fault log here.</p>
      </section>
    );
  }

  return (
    <section aria-labelledby="events-h">
      <div className="pane-title">
        <h2 id="events-h">Events</h2>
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
        <button className="ghost" onClick={() => setFilter(NO_FILTER)} disabled={visible.length === events.length}>
          Clear filters
        </button>
      </div>
      <p className="shown" aria-live="polite">
        Showing {visible.length} of {events.length} event(s).
      </p>
      {visible.length === 0 && <p className="muted">No events match the selected filters.</p>}
      {visible.length > 0 && (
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
            </tr>
          </thead>
          <tbody>
            {visible.map((ev) => {
              const iv = ev.action_id ? interventions.get(ev.action_id) : undefined;
              const delayed = ev.result === "faulted" && iv?.action.type === "delay";
              return (
                <tr
                  key={ev.event_id}
                  className={selectedId === ev.event_id ? "selected" : ""}
                  onClick={() => onSelect(ev.event_id)}
                >
                  <td className="t">
                    <button
                      className="event-row"
                      aria-pressed={selectedId === ev.event_id}
                      aria-label={`${ev.phase}/${ev.result} at ${ev.monotonic_offset_ms - start} ms, ${ev.source} to ${ev.target} ${ev.method} ${ev.normalized_path}`}
                    >
                      {ev.monotonic_offset_ms - start} ms
                    </button>
                  </td>
                  <td className="route">
                    {ev.source} &rarr; {ev.target}
                  </td>
                  <td>
                    <span className="path">
                      {ev.method} {ev.normalized_path}
                    </span>{" "}
                    <span className="attempt">attempt {ev.attempt}</span>
                  </td>
                  <td>{ev.phase}</td>
                  <td>
                    <span className={`res res-${ev.result}`}>{ev.phase === "fault" ? `fault: ${ev.result}` : ev.result}</span>
                    {statusText(ev) ? <span className="path"> {statusText(ev)}</span> : null}
                    {ev.action_id && ev.result !== "held" && <span className="mark chip"> {ev.action_id}</span>}
                    {ev.action_id && ev.result === "held" && <span className="attempt"> {ev.action_id} not applied</span>}
                    {delayed && <span className="attempt"> delayed {iv?.action.delay_ms ?? 0}ms</span>}
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      )}
    </section>
  );
}
