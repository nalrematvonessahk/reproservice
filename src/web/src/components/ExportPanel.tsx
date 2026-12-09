import { useState } from "react";
import { describeError, exportRun } from "../api";
import type { ErrorView } from "../api";
import { buildExportDocument, exportFilename, mayBeTruncated, serializeExport } from "../exportDoc";
import { CopyButton } from "./Value";
import type { ExportDocument, ReduceResult, Run, Scenario } from "../types";

interface Props {
  run: Run;
  scenario: Scenario;
  reduction: ReduceResult | null;
}

function Check() {
  return (
    <svg className="check" width="14" height="14" viewBox="0 0 14 14" aria-hidden="true" focusable="false">
      <path d="M2.5 7.5 L5.5 10.5 L11.5 3.5" />
    </svg>
  );
}

export default function ExportPanel({ run, scenario, reduction }: Props) {
  const [doc, setDoc] = useState<ExportDocument | null>(null);
  const [truncated, setTruncated] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<ErrorView | null>(null);

  async function handleExport() {
    setBusy(true);
    setError(null);
    try {
      const payload = await exportRun(run.run_id);
      setDoc(buildExportDocument(payload, scenario, reduction));
      setTruncated(mayBeTruncated(payload));
    } catch (e) {
      setDoc(null);
      setError(describeError(e));
    } finally {
      setBusy(false);
    }
  }

  function handleDownload() {
    if (!doc) return;
    const blob = new Blob([serializeExport(doc)], { type: "application/json" });
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = exportFilename(doc.run);
    // Some browsers only honour click() on an anchor that is attached to the page.
    document.body.appendChild(a);
    a.click();
    a.remove();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
  }

  const faults = scenario.interventions.length;
  const json = doc ? serializeExport(doc) : "";

  return (
    <section className="export step-panel" aria-labelledby="export-h">
      <div className="section-title">
        <h2 id="export-h">Export evidence</h2>
      </div>
      <p className="lead">One JSON file with what is needed to check this verdict later.</p>
      <ul className="export-list">
        <li>
          <Check />
          <span>{doc ? `The run and its ${doc.events.length} event${doc.events.length === 1 ? "" : "s"}` : "The run and its full event log"}</span>
        </li>
        <li>
          <Check />
          <span>
            The scenario configuration shown on this page ({faults} fault{faults === 1 ? "" : "s"})
          </span>
        </li>
        {reduction ? (
          <li>
            <Check />
            <span>
              The reduction result (<code>{reduction.algorithm}</code>, <code>{reduction.stop_reason}</code>)
            </span>
          </li>
        ) : (
          <li className="absent">
            <span className="dash" aria-hidden="true" />
            <span>No reduction yet; reduce first to include it</span>
          </li>
        )}
        <li>
          <Check />
          <span>Secret headers removed by the controller; the log holds no headers or bodies</span>
        </li>
      </ul>
      <div className="controls">
        <button className="primary" onClick={handleExport} disabled={busy}>
          {busy ? "Exporting..." : doc ? "Refresh export" : "Export JSON"}
        </button>
        <button className="ghost" onClick={handleDownload} disabled={!doc}>
          Download JSON
        </button>
        {doc ? (
          <CopyButton className="ghost" text={json} label="Copy JSON" />
        ) : (
          <button className="ghost" disabled>
            Copy JSON
          </button>
        )}
      </div>
      {error && (
        <div className="banner banner-error" role="alert">
          <strong>{error.code}</strong>
          <p>{error.message}</p>
          {error.correlation_id && <p className="small">correlation_id: {error.correlation_id}</p>}
        </div>
      )}
      {doc && (
        <>
          <p className="export-meta">
            <code>{exportFilename(doc.run)}</code>
            <span className="num">{doc.events.length} event(s)</span>
            <span>schema_version {doc.schema_version}</span>
            <span>outcome {doc.run.outcome || doc.run.state}</span>
            {doc.reduction ? <span>includes reduction</span> : null}
            {doc.events.length === 0 ? <span>this run produced no events</span> : null}
          </p>
          {truncated && (
            <div className="banner banner-warning" role="alert">
              <strong>Event log may be truncated</strong>
              <p>The controller returns at most 10000 events and does not say when it cuts the list.</p>
            </div>
          )}
          <pre className="export-pre" tabIndex={0} role="region" aria-label="Export JSON preview">
            {json}
          </pre>
        </>
      )}
    </section>
  );
}
