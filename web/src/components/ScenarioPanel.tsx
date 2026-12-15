import { useState } from "react";
import { Check, FileUp } from "lucide-react";
import { createScenario, describeError } from "../api";
import type { ErrorView } from "../api";
import { normalizeScenario } from "../scenario";
import { BUILTIN_EXAMPLES } from "../examples";
import type { Scenario } from "../types";
import EnvironmentMismatch from "./EnvironmentMismatch";
import { t } from "../i18n";

interface Props {
  onLoaded: (scenario: Scenario, versionId: string) => void;
  disabled: boolean;
  initialKey?: string;
}

function exampleFor(key: string | undefined) {
  return BUILTIN_EXAMPLES.find((e) => e.key === key) ?? BUILTIN_EXAMPLES[0];
}

export default function ScenarioPanel({ onLoaded, disabled, initialKey }: Props) {
  const [text, setText] = useState(() => JSON.stringify(exampleFor(initialKey).scenario, null, 2));
  const [exampleKey, setExampleKey] = useState<string | null>(() => exampleFor(initialKey).key);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<ErrorView | null>(null);

  function pickExample(key: string) {
    setExampleKey(key);
    const found = BUILTIN_EXAMPLES.find((e) => e.key === key);
    if (found) {
      setText(JSON.stringify(found.scenario, null, 2));
      setError(null);
    }
  }

  async function handleLoad(repin = false) {
    setError(null);
    let parsed: unknown;
    try {
      parsed = JSON.parse(text);
    } catch (e) {
      setError({
        code: "INVALID_JSON",
        message: e instanceof Error ? e.message : t("could not parse JSON"),
        correlation_id: "",
      });
      return;
    }
    if (parsed === null || typeof parsed !== "object" || Array.isArray(parsed)) {
      setError({ code: "INVALID_JSON", message: t("A scenario must be a JSON object."), correlation_id: "" });
      return;
    }
    setBusy(true);
    try {
      const res = await createScenario(parsed, { repin });
      const pinned = res.environment ? { ...(parsed as object), environment: res.environment } : parsed;
      onLoaded(normalizeScenario(pinned), res.version_id);
    } catch (e) {
      setError(describeError(e));
    } finally {
      setBusy(false);
    }
  }

  function handleUpload(e: React.ChangeEvent<HTMLInputElement>) {
    const file = e.target.files?.[0];
    if (!file) return;
    const reader = new FileReader();
    reader.onerror = () =>
      setError({ code: "FILE_READ_ERROR", message: t("Could not read {file}.", { file: file.name }), correlation_id: "" });
    reader.onload = () => {
      setText(String(reader.result ?? ""));
      setExampleKey(null);
      setError(null);
    };
    reader.readAsText(file);
    e.target.value = "";
  }

  return (
    <section className="loader" aria-labelledby="loader-h">
      <div className="page-head">
        <h2 id="loader-h" className="page-title">
          {t("Load a failure scenario")}
        </h2>
        <p className="lede">{t("Pick an example, paste JSON or upload a file. The controller validates it and creates a version you can run.")}</p>
      </div>

      <div className="loader-grid">
        <div className="loader-main">
          <div data-guide="scenario" className={`paste${error && error.code !== "ENVIRONMENT_MISMATCH" ? " has-error" : ""}`}>
            <div className="paste-head">
              <label htmlFor="scenario-text">{t("Scenario JSON")}</label>
              <span className="muted small">{t("paste or edit")}</span>
            </div>
            <textarea
              id="scenario-text"
              value={text}
              onChange={(e) => {
                setText(e.target.value);
                setExampleKey(null);
              }}
              rows={16}
              spellCheck={false}
              disabled={disabled}
            />
            {error && error.code !== "ENVIRONMENT_MISMATCH" && (
              <div className="paste-error" role="alert">
                <strong>{error.code}</strong>
                <p>{error.message}</p>
                {error.field && (
                  <p className="small">
                    {t("field")} <code>{error.field}</code>
                  </p>
                )}
                {error.correlation_id && <p className="small muted">correlation_id: {error.correlation_id}</p>}
              </div>
            )}
          </div>

          {error && error.code === "ENVIRONMENT_MISMATCH" && (
            <EnvironmentMismatch error={error} onRepin={() => handleLoad(true)} repinBusy={busy} />
          )}

          <div className="row loader-actions">
            <label htmlFor="scenario-upload" className="file-label">
              <FileUp size={15} aria-hidden />
              {t("Upload file")}
              <input id="scenario-upload" type="file" accept=".json,application/json" onChange={handleUpload} disabled={disabled} />
            </label>
            <button data-guide="load" onClick={() => handleLoad()} disabled={busy || disabled}>
              {busy ? t("Validating...") : t("Validate & load scenario")}
            </button>
          </div>
        </div>

        <aside className="loader-side" aria-labelledby="examples-h">
          <h3 id="examples-h">{t("Examples")}</h3>
          <div className="examples">
            {BUILTIN_EXAMPLES.map((ex) => (
              <div className={`example${exampleKey === ex.key ? " selected" : ""}`} key={ex.key}>
                <div>
                  <strong>{ex.label}</strong>
                  <div className="d">{t(ex.description)}</div>
                </div>
                <button
                  id={`example-${ex.key}`}
                  className="secondary"
                  aria-pressed={exampleKey === ex.key}
                  aria-label={t("Use {name}", { name: ex.label })}
                  onClick={() => pickExample(ex.key)}
                  disabled={disabled}
                >
                  {exampleKey === ex.key ? (
                    <>
                      <Check size={14} aria-hidden />
                      {t("Selected")}
                    </>
                  ) : (
                    t("Use example")
                  )}
                </button>
              </div>
            ))}
          </div>
        </aside>
      </div>
    </section>
  );
}
