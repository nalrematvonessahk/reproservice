import { useMemo, useState } from "react";
import type { RunEvent, Scenario } from "../types";
import { NO_FILTER, distinct, filterEvents } from "../events";
import type { EventFilter } from "../events";
import { runStart } from "../lanes";
import { statusText } from "../grpc";
import { t } from "../i18n";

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
          <h2 id="events-h">{t("Events")}</h2>
        </div>
        <p className="muted">{t("No events yet. Start a run to see the proxy's request, response and fault log here.")}</p>
      </section>
    );
  }

  return (
    <section aria-labelledby="events-h">
      <div className="pane-title">
        <h2 id="events-h">{t("Events")}</h2>
      </div>
      <div className="filters">
        <div>
          <label htmlFor="filter-service">{t("Service")}</label>
          <select id="filter-service" value={filter.service} onChange={(e) => setFilter({ ...filter, service: e.target.value })}>
            <option value="">{t("All services")}</option>
            {services.map((v) => (
              <option key={v} value={v}>
                {v}
              </option>
            ))}
          </select>
        </div>
        <div>
          <label htmlFor="filter-phase">{t("Event phase")}</label>
          <select id="filter-phase" value={filter.phase} onChange={(e) => setFilter({ ...filter, phase: e.target.value })}>
            <option value="">{t("All phases")}</option>
            {phases.map((v) => (
              <option key={v} value={v}>
                {v}
              </option>
            ))}
          </select>
        </div>
        <div>
          <label htmlFor="filter-result">{t("Event result")}</label>
          <select id="filter-result" value={filter.result} onChange={(e) => setFilter({ ...filter, result: e.target.value })}>
            <option value="">{t("All results")}</option>
            {results.map((v) => (
              <option key={v} value={v}>
                {v}
              </option>
            ))}
          </select>
        </div>
        <button className="ghost" onClick={() => setFilter(NO_FILTER)} disabled={visible.length === events.length}>
          {t("Clear filters")}
        </button>
      </div>
      <p className="shown" aria-live="polite">
        {t("Showing {n} of {total} event(s).", { n: visible.length, total: events.length })}
      </p>
      {visible.length === 0 && <p className="muted">{t("No events match the selected filters.")}</p>}
      {visible.length > 0 && (
        <table className="events">
          <thead>
            <tr>
              <th scope="col" className="t">
                {t("Time")}
              </th>
              <th scope="col">{t("Route")}</th>
              <th scope="col">{t("Request")}</th>
              <th scope="col">{t("Phase")}</th>
              <th scope="col">{t("Result")}</th>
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
                      aria-label={t("{phase}/{result} at {at} ms, {source} to {target} {method} {path}", {
                        phase: ev.phase,
                        result: ev.result,
                        at: ev.monotonic_offset_ms - start,
                        source: ev.source,
                        target: ev.target,
                        method: ev.method,
                        path: ev.normalized_path,
                      })}
                    >
                      {t("{n} ms", { n: ev.monotonic_offset_ms - start })}
                    </button>
                  </td>
                  <td className="route">
                    {ev.source} &rarr; {ev.target}
                  </td>
                  <td>
                    <span className="path">
                      {ev.method} {ev.normalized_path}
                    </span>{" "}
                    <span className="attempt">{t("attempt {n}", { n: ev.attempt })}</span>
                  </td>
                  <td>{ev.phase}</td>
                  <td>
                    <span className={`res res-${ev.result}`}>{ev.phase === "fault" ? `fault: ${ev.result}` : ev.result}</span>
                    {statusText(ev) ? <span className="path"> {statusText(ev)}</span> : null}
                    {ev.action_id && ev.result !== "held" && <span className="mark chip"> {ev.action_id}</span>}
                    {ev.action_id && ev.result === "held" && <span className="attempt"> {t("{id} not applied", { id: ev.action_id })}</span>}
                    {delayed && <span className="attempt"> {t("delayed {n}ms", { n: iv?.action.delay_ms ?? 0 })}</span>}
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
