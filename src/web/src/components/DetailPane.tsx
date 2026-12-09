import { useMemo, useState } from "react";
import type { Run, RunEvent, Scenario } from "../types";
import { actionLabel, buildCauseChain } from "../chain";
import { runStart } from "../lanes";
import { CopyButton, Trunc } from "./Value";

interface Props {
  event: RunEvent | null;
  events: RunEvent[];
  scenario: Scenario;
  run: Run | null;
  onSelect: (eventId: string) => void;
}

function resultText(e: RunEvent): string {
  return e.phase === "fault" ? `fault: ${e.result}` : e.result;
}

function localTime(iso: string): string {
  const t = Date.parse(iso);
  if (!Number.isFinite(t)) return iso;
  const d = new Date(t);
  const pad = (n: number, w = 2) => String(n).padStart(w, "0");
  return `${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}.${pad(d.getMilliseconds(), 3)}`;
}

// Chain refs read "<event id> at <n> ms" or "run <id>": show the time first and shorten the id.
function RefText({ text }: { text: string }) {
  const m = text.match(/^(\S+) at (-?\d+ ms)$/);
  if (m) {
    return (
      <span className="ref">
        <span className="num">{m[2]}</span> <Trunc value={m[1]} max={22} inert />
      </span>
    );
  }
  const r = text.match(/^run (\S+)$/);
  if (r) {
    return (
      <span className="ref">
        run <Trunc value={r[1]} max={22} inert />
      </span>
    );
  }
  return <span className="ref">{text}</span>;
}

export default function DetailPane({ event, events, scenario, run, onSelect }: Props) {
  const [showJson, setShowJson] = useState(false);
  const intervention = event?.action_id ? scenario.interventions.find((iv) => iv.id === event.action_id) ?? null : null;
  const parent = event?.parent_event_id ? events.find((e) => e.event_id === event.parent_event_id) ?? null : null;
  const swallowedBy = event ? events.find((e) => e.parent_event_id === event.event_id && e.phase === "fault") ?? null : null;
  const start = useMemo(() => runStart(events), [events]);
  const chain = useMemo(
    () => buildCauseChain(event, events, scenario.interventions, run, scenario.invariant_id),
    [event, events, scenario, run]
  );
  const rel = (e: RunEvent) => e.monotonic_offset_ms - start;

  return (
    <aside className="pane detail" aria-labelledby="detail-h">
      <div className="pane-title">
        <h2 id="detail-h">Event detail</h2>
        {event && <span className="count num">{rel(event)} ms</span>}
      </div>
      {!event && (
        <p className="hint">
          Select an event on the lanes or in the table to see its route, the fault that acted on it and what followed.
        </p>
      )}
      {event && (
        <div className="detail-body" key={event.event_id}>
          <dl className="kv">
            <dt>Route</dt>
            <dd>
              {event.source} → {event.target}
            </dd>
            <dt>Request</dt>
            <dd>
              <code>
                {event.method} {event.normalized_path}
              </code>
            </dd>
            <dt>Attempt</dt>
            <dd className="num">{event.attempt}</dd>
            <dt>Phase</dt>
            <dd>{event.phase}</dd>
            <dt>Result</dt>
            <dd>
              <span className={`res res-${event.result}`}>{resultText(event)}</span>
              {event.status_code ? <span className="num"> {event.status_code}</span> : null}
            </dd>
            {event.action_id && (
              <>
                <dt>Fault</dt>
                <dd>
                  {event.result === "held" ? (
                    <>
                      <code>{event.action_id}</code>
                      <span className="block small">Not applied: the request was released without this fault.</span>
                    </>
                  ) : (
                    <>
                      <span className="mark">{intervention ? actionLabel(intervention) : "Injected fault"}</span>
                      <span className="block">
                        <code>{event.action_id}</code>
                      </span>
                      {!intervention && <span className="block small muted">Not defined in the loaded scenario.</span>}
                    </>
                  )}
                </dd>
              </>
            )}
            {event.result === "faulted" && event.phase === "response" && intervention?.action.type === "delay" && (
              <>
                <dt>Effect</dt>
                <dd>
                  Held for <span className="num">{intervention.action.delay_ms ?? 0} ms</span>, then forwarded. Status{" "}
                  {event.status_code ?? "n/a"} is the upstream's real answer.
                </dd>
              </>
            )}
            {parent && (
              <>
                <dt>Swallowed</dt>
                <dd>
                  <button className="inline-link" onClick={() => onSelect(parent.event_id)}>
                    {parent.phase} {parent.status_code ?? ""} at {rel(parent)} ms
                  </button>
                  <span className="block small muted">
                    The response this fault acted on, from {parent.target} to {parent.source}.
                  </span>
                </dd>
              </>
            )}
            {swallowedBy && (
              <>
                <dt>Swallowed by</dt>
                <dd>
                  <button className="inline-link" onClick={() => onSelect(swallowedBy.event_id)}>
                    fault {swallowedBy.result} at {rel(swallowedBy)} ms
                  </button>
                </dd>
              </>
            )}
            {intervention && (
              <>
                <dt>Selector</dt>
                <dd>
                  <code className="selector">
                    {intervention.selector.logical_operation} / {intervention.selector.source} → {intervention.selector.target} /{" "}
                    {intervention.selector.method} {intervention.selector.normalized_path} / attempt {intervention.selector.attempt}
                  </code>
                </dd>
              </>
            )}
            <dt>Operation</dt>
            <dd>{event.logical_operation}</dd>
            <dt>Event id</dt>
            <dd className="with-copy">
              <Trunc value={event.event_id} max={15} />
              <CopyButton className="ghost tiny" text={event.event_id} label="Copy" />
            </dd>
            <dt>Recorded</dt>
            <dd className="num" title={event.created_at}>
              {localTime(event.created_at)}
            </dd>
          </dl>

          <h3 className="sub">Cause chain</h3>
          {chain.length === 0 ? (
            <p className="hint">No fault acted on this event, so there is no chain to show.</p>
          ) : (
            <>
              <ol className="chain">
                {chain.map((step, i) => (
                  <li key={`${step.kind}-${i}`} className={`chain-${step.kind}${step.breach ? " breach" : ""}${step.eventId === event.event_id ? " here" : ""}`}>
                    <span className="dot" aria-hidden="true" />
                    {step.eventId ? (
                      <button onClick={() => onSelect(step.eventId as string)} aria-current={step.eventId === event.event_id ? "true" : undefined}>
                        <span className="what">{step.title}</span>
                        <RefText text={step.ref} />
                      </button>
                    ) : (
                      <div>
                        <span className={`what ${step.breach ? "breach-text" : ""}`}>{step.title}</span>
                        <RefText text={step.ref} />
                      </div>
                    )}
                  </li>
                ))}
              </ol>
              {chain[chain.length - 1].kind !== "outcome" && (
                <p className="hint small">The chain ends here: the run has not reached a verdict yet.</p>
              )}
            </>
          )}
        </div>
      )}

      {run && (
        <div className="raw">
          <button className="linkish" onClick={() => setShowJson((v) => !v)} aria-expanded={showJson}>
            {showJson ? "Hide raw run JSON" : "Show raw run JSON"}
          </button>
          {showJson && (
            <pre tabIndex={0} role="region" aria-label="Raw run JSON">
              {JSON.stringify(run, null, 2)}
            </pre>
          )}
        </div>
      )}
    </aside>
  );
}
