import { useState } from "react";
import { describeError, exportRun } from "../api";
import type { ErrorView } from "../api";
import { buildExportDocument, exportFilename, mayBeTruncated, serializeExport } from "../exportDoc";
import type { ExportDocument, ReduceResult, Run, Scenario } from "../types";
import { showToast } from "../toast";
import { t } from "../i18n";

interface Props {
  run: Run;
  scenario: Scenario;
  reduction: ReduceResult | null;
}

export default function ExportPanel({ run, scenario, reduction }: Props) {
  const [doc, setDoc] = useState<ExportDocument | null>(null);
  const [truncated, setTruncated] = useState(false);
  const [busy, setBusy] = useState(false);
  const [copied, setCopied] = useState(false);
  const [error, setError] = useState<ErrorView | null>(null);

  async function handleExport() {
    setBusy(true);
    setError(null);
    try {
      const payload = await exportRun(run.run_id);
      setCopied(false);
      setDoc(buildExportDocument(payload, scenario, reduction));
      setTruncated(mayBeTruncated(payload));
    } catch (e) {
      setDoc(null);
      setError(describeError(e));
    } finally {
      setBusy(false);
    }
  }

  async function handleCopy() {
    if (!doc) return;
    try {
      await navigator.clipboard.writeText(serializeExport(doc));
      setCopied(true);
      showToast("success", t("Export copied"), t("The JSON is on the clipboard."));
    } catch {
      setCopied(false);
      showToast("error", t("Could not copy"), t("The browser refused clipboard access. Use Download JSON instead."));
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
    showToast("success", t("Export downloaded"), a.download);
  }

  return (
    <section className="export" aria-labelledby="export-h">
      <div className="pane-title">
        <h2 id="export-h">{t("Export evidence")}</h2>
      </div>
      <ul className="export-list">
        <li>
          <span className="ok" aria-hidden="true">+</span>
          <span>{t("The run and its full event log")}</span>
        </li>
        <li>
          <span className="ok" aria-hidden="true">+</span>
          <span>{t("The scenario configuration shown on this page")}</span>
        </li>
        <li>
          <span className="ok" aria-hidden="true">+</span>
          <span>{reduction ? t("The reduction result") : t("The reduction result, once you have reduced")}</span>
        </li>
        <li>
          <span className="ok" aria-hidden="true">+</span>
          <span>{t("Secret headers removed by the controller; the log holds no headers or bodies")}</span>
        </li>
      </ul>
      <div className="row" data-guide="export">
        <button onClick={handleExport} disabled={busy}>
          {busy ? t("Exporting...") : doc ? t("Refresh export") : t("Export JSON")}
        </button>
        <button className="ghost" onClick={handleDownload} disabled={!doc}>
          {t("Download JSON")}
        </button>
        <button className="ghost" onClick={handleCopy} disabled={!doc}>
          {copied ? t("Copied") : t("Copy JSON")}
        </button>
      </div>
      {error && (
        <div className="banner banner-error" role="alert">
          <strong>{error.code}</strong>
          <p>{error.message}</p>
          {error.correlation_id && <p className="small muted">correlation_id: {error.correlation_id}</p>}
        </div>
      )}
      {doc && (
        <>
          <p className="small muted">
            {t("{n} event(s)", { n: doc.events.length })} &middot; schema_version {doc.schema_version} &middot; {t("outcome")}{" "}
            {doc.run.outcome || doc.run.state}
            {doc.reduction ? ` · ${t("includes reduction")}` : ""}
            {doc.events.length === 0 ? ` · ${t("this run produced no events")}` : ""}
          </p>
          {truncated && (
            <div className="banner banner-warning" role="alert">
              <strong>{t("Event log may be truncated")}</strong>
              <p>{t("The controller returns at most 10000 events and does not say when it cuts the list.")}</p>
            </div>
          )}
          <pre className="export-pre" tabIndex={0} role="region" aria-label={t("Export JSON preview")}>{serializeExport(doc)}</pre>
        </>
      )}
    </section>
  );
}
