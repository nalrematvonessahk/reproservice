import { useMemo, useState } from "react";
import type { Run, RunEvent, Scenario } from "../types";
import { buildCauseChain } from "../chain";
import { runStart } from "../lanes";

interface Props {
  event: RunEvent | null;
  events: RunEvent[];
  scenario: Scenario;
  run: Run | null;
  onSelect: (eventId: string) => void;
}

export default function DetailPane({ event, events, scenario, run, onSelect }: Props) {
  const [showJson, setShowJson] = useState(false);
  const intervention = event?.action_id ? scenario.interventions.find((iv) => iv.id === event.action_id) ?? null : null;
  const parent = event?.parent_event_id ? events.find((e) => e.event_id === event.parent_event_id) ?? null : null;
  const chain = useMemo(
    () => buildCauseChain(event, events, scenario.interventions, run, scenario.invariant_id),
    [event, events, scenario, run]
  );

  return (
    <aside className="pane detail" aria-label="Event detail">
      <div className="pane-title">
        <h2>Event detail</h2>
      </div>
      {!event && <p className="hint">Select an event on the lanes or in the table to see its route, the fault that acted on it and what followed.</p>}
      {event && (
        <>
          <dl className="kv">
            <dt>event_id</dt>
            <dd>
              <code>{event.event_id}</code>
            </dd>
            <dt>logical_operation</dt>
            <dd>{event.logical_operation}</dd>
            <dt>selector</dt>
            <dd>
              <code>
                {event.source} &rarr; {event.target} {event.method} {event.normalized_path}
              </code>{" "}
              (attempt {event.attempt})
            </dd>
            <dt>phase / result</dt>
            <dd>
              {event.phase} / {event.result}
              {event.status_code ? ` (status ${event.status_code})` : ""}
            </dd>
            {event.action_id && (
              <>
                <dt>action_id</dt>
                <dd>
                  <span className={event.result === "held" ? "" : "mark"}>
                    <code>{event.action_id}</code>
                  </span>
                  {event.result === "held" && " (not applied: the request was released without this fault)"}
                </dd>
                <dt>intervention</dt>
                <dd>
                  {intervention ? (
                    <>
                      {intervention.action.type}
                      {intervention.action.delay_ms ? ` ${intervention.action.delay_ms}ms` : ""}
                      {intervention.action.status_code ? ` status ${intervention.action.status_code}` : ""} &mdash; selector{" "}
                      {intervention.selector.logical_operation} / {intervention.selector.source} &rarr; {intervention.selector.target} /{" "}
                      {intervention.selector.method} {intervention.selector.normalized_path} / attempt {intervention.selector.attempt}
                    </>
                  ) : (
                    <span className="muted">not defined in the loaded scenario</span>
                  )}
                </dd>
              </>
            )}
            {event.result === "faulted" && event.phase === "response" && intervention?.action.type === "delay" && (
              <>
                <dt>fault effect</dt>
                <dd>
                  The request was held for {intervention.action.delay_ms ?? 0}ms and then forwarded; the status {event.status_code ?? "n/a"} is
                  the upstream's real answer.
                </dd>
              </>
            )}
            <dt>monotonic_offset_ms</dt>
            <dd>{event.monotonic_offset_ms}</dd>
            <dt>created_at</dt>
            <dd>{event.created_at}</dd>
          </dl>

          {parent && (
            <div className="parent-link">
              <h3 className="sub">Parent event</h3>
              <p>
                The response this fault acted on: {parent.phase}/{parent.result} for {parent.source} &rarr; {parent.target} {parent.method}{" "}
                {parent.normalized_path} (status {parent.status_code ?? "n/a"}) at {parent.monotonic_offset_ms - runStart(events)}ms
              </p>
            </div>
          )}

          <h3 className="sub">Cause chain</h3>
          {chain.length === 0 ? (
            <p className="hint">No fault acted on this event, so there is no chain to show.</p>
          ) : (
            <ol className="chain">
              {chain.map((step, i) => (
                <li key={`${step.kind}-${i}`}>
                  <span className={`dot ${step.kind === "fault" ? "fault" : step.breach ? "breach" : ""}`} aria-hidden="true" />
                  {step.eventId ? (
                    <button onClick={() => onSelect(step.eventId as string)}>
                      <span className="what">{step.title}</span>
                      <span className="ref">{step.ref}</span>
                    </button>
                  ) : (
                    <div>
                      <span className={`what ${step.breach ? "breach-text" : ""}`}>{step.title}</span>
                      <span className="ref">{step.ref}</span>
                    </div>
                  )}
                </li>
              ))}
            </ol>
          )}
        </>
      )}

      {run && (
        <>
          <button className="link-button" onClick={() => setShowJson((v) => !v)}>
            {showJson ? "Hide raw run JSON" : "Show raw run JSON"}
          </button>
          {showJson && (
            <pre tabIndex={0} role="region" aria-label="Raw run JSON">
              {JSON.stringify(run, null, 2)}
            </pre>
          )}
        </>
      )}
    </aside>
  );
}
