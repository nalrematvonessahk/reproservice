import { useEffect, useMemo, useRef, useState } from "react";
import { X } from "lucide-react";
import type { Run, RunEvent, Scenario } from "../types";
import { buildCauseChain } from "../chain";
import { statusText } from "../grpc";
import { runStart } from "../lanes";
import { getLang, t } from "../i18n";

interface Props {
  event: RunEvent | null;
  events: RunEvent[];
  scenario: Scenario;
  run: Run | null;
  onSelect: (eventId: string) => void;
  // At 760 px and below the pane is a bottom sheet that opens when the user picks an event.
  sheetOpen?: boolean;
  onCloseSheet?: () => void;
}

const MOBILE = "(max-width: 760px)";

export default function DetailPane({ event, events, scenario, run, onSelect, sheetOpen = false, onCloseSheet }: Props) {
  const closeBtn = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    if (!sheetOpen || !window.matchMedia?.(MOBILE).matches) return;
    const opener = document.activeElement as HTMLElement | null;
    closeBtn.current?.focus();
    function onKey(e: KeyboardEvent) {
      if (e.key === "Escape") onCloseSheet?.();
    }
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("keydown", onKey);
      opener?.focus?.();
    };
  }, [sheetOpen, onCloseSheet]);
  const [showJson, setShowJson] = useState(false);
  const intervention = event?.action_id ? scenario.interventions.find((iv) => iv.id === event.action_id) ?? null : null;
  const parent = event?.parent_event_id ? events.find((e) => e.event_id === event.parent_event_id) ?? null : null;
  const lang = getLang(); // the chain holds translated texts
  const chain = useMemo(
    () => buildCauseChain(event, events, scenario.interventions, run, scenario.invariant_id),
    [event, events, scenario, run, lang]
  );

  return (
    <aside className={sheetOpen ? "pane detail sheet-open" : "pane detail"} aria-label={t("Event detail")}>
      <span className="sheet-grab" aria-hidden="true" />
      <div className="pane-title">
        <h2>{t("Event detail")}</h2>
        {onCloseSheet && (
          <button ref={closeBtn} className="icon-button sheet-close" aria-label={t("Close event detail")} onClick={onCloseSheet}>
            <X size={16} aria-hidden />
          </button>
        )}
      </div>
      {!event && <p className="hint">{t("Select an event on the lanes or in the table to see its route, the fault that acted on it and what followed.")}</p>}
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
              ({t("attempt {n}", { n: event.attempt })})
            </dd>
            <dt>{t("phase / result")}</dt>
            <dd>
              {event.phase} / {event.result}
              {statusText(event) ? ` (${t("status {code}", { code: statusText(event) })})` : ""}
            </dd>
            {event.action_id && (
              <>
                <dt>action_id</dt>
                <dd>
                  <span className={event.result === "held" ? "" : "mark"}>
                    <code>{event.action_id}</code>
                  </span>
                  {event.result === "held" && ` ${t("(not applied: the request was released without this fault)")}`}
                </dd>
                <dt>{t("intervention")}</dt>
                <dd>
                  {intervention ? (
                    <>
                      {intervention.action.type}
                      {intervention.action.delay_ms ? ` ${intervention.action.delay_ms}ms` : ""}
                      {intervention.action.status_code ? ` ${t("status {code}", { code: intervention.action.status_code })}` : ""} &mdash; selector{" "}
                      {intervention.selector.logical_operation} / {intervention.selector.source} &rarr; {intervention.selector.target} /{" "}
                      {intervention.selector.method} {intervention.selector.normalized_path} / {t("attempt {n}", { n: intervention.selector.attempt })}
                    </>
                  ) : (
                    <span className="muted">{t("not defined in the loaded scenario")}</span>
                  )}
                </dd>
              </>
            )}
            {event.result === "faulted" && event.phase === "response" && intervention?.action.type === "delay" && (
              <>
                <dt>{t("fault effect")}</dt>
                <dd>
                  {t("The request was held for {n}ms and then forwarded; the status {code} is the upstream's real answer.", {
                    n: intervention.action.delay_ms ?? 0,
                    code: event.status_code ?? "n/a",
                  })}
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
              <h3 className="sub">{t("Parent event")}</h3>
              <p>
                {t("The response this fault acted on: {phase}/{result} for {source} → {target} {method} {path} (status {code}) at {at}ms", {
                  phase: parent.phase,
                  result: parent.result,
                  source: parent.source,
                  target: parent.target,
                  method: parent.method,
                  path: parent.normalized_path,
                  code: statusText(parent) || "n/a",
                  at: parent.monotonic_offset_ms - runStart(events),
                })}
              </p>
            </div>
          )}

          <h3 className="sub" data-guide="detail">{t("Cause chain")}</h3>
          {chain.length === 0 ? (
            <p className="hint">{t("No fault acted on this event, so there is no chain to show.")}</p>
          ) : (
            <ol className="chain" data-guide="detail">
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
            {showJson ? t("Hide raw run JSON") : t("Show raw run JSON")}
          </button>
          {showJson && (
            <pre tabIndex={0} role="region" aria-label={t("Raw run JSON")}>
              {JSON.stringify(run, null, 2)}
            </pre>
          )}
        </>
      )}
    </aside>
  );
}
