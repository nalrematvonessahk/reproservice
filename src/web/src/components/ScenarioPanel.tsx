import { useMemo, useState } from "react";
import { createScenario, describeError } from "../api";
import type { ErrorView } from "../api";
import { normalizeScenario } from "../scenario";
import { BUILTIN_EXAMPLES } from "../examples";
import type { Scenario } from "../types";
import EnvironmentMismatch from "./EnvironmentMismatch";

interface Props {
  onLoaded: (scenario: Scenario, versionId: string) => void;
  disabled: boolean;
}

interface Summary {
  faults: number;
  invariant: string;
}

function summarize(raw: unknown): Summary | null {
  if (!raw || typeof raw !== "object") return null;
  const s = raw as { interventions?: unknown; invariant_id?: unknown };
  return {
    faults: Array.isArray(s.interventions) ? s.interventions.length : 0,
    invariant: typeof s.invariant_id === "string" ? s.invariant_id : "",
  };
}

export default function ScenarioPanel({ onLoaded, disabled }: Props) {
  const [text, setText] = useState(() => JSON.stringify(BUILTIN_EXAMPLES[0].scenario, null, 2));
  const [exampleKey, setExampleKey] = useState(BUILTIN_EXAMPLES[0].key);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<ErrorView | null>(null);
  const [fileName, setFileName] = useState<string | null>(null);
  const examples = useMemo(() => BUILTIN_EXAMPLES.map((ex) => ({ ...ex, summary: summarize(ex.scenario) })), []);

  function pickExample(key: string) {
    setExampleKey(key);
    setFileName(null);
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
        message: e instanceof Error ? e.message : "could not parse JSON",
        correlation_id: "",
      });
      return;
    }
    if (parsed === null || typeof parsed !== "object" || Array.isArray(parsed)) {
      setError({ code: "INVALID_JSON", message: "A scenario must be a JSON object.", correlation_id: "" });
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
    reader.onerror = () => setError({ code: "FILE_READ_ERROR", message: `Could not read ${file.name}.`, correlation_id: "" });
    reader.onload = () => {
      setText(String(reader.result ?? ""));
      setFileName(file.name);
      setExampleKey("");
      setError(null);
    };
    reader.readAsText(file);
    e.target.value = "";
  }

  const fieldError = error && error.code !== "ENVIRONMENT_MISMATCH" ? error : null;

  return (
    <section className="loader" aria-labelledby="loader-h">
      <h2 id="loader-h">Load a failure scenario</h2>
      <p className="lead">Pick an example or paste scenario JSON. Validating it creates a version you can run.</p>

      <h3 className="sub">Built-in examples</h3>
      <ul className="examples">
        {examples.map((ex) => (
          <li className={`example${exampleKey === ex.key ? " chosen" : ""}`} key={ex.key}>
            <div className="ex-text">
              <code className="ex-name">{ex.label}</code>
              <span className="d">{ex.description}</span>
              {ex.summary && (
                <span className="ex-facts">
                  <span className="num">
                    {ex.summary.faults} fault{ex.summary.faults === 1 ? "" : "s"}
                  </span>
                  {ex.summary.invariant && (
                    <span>
                      invariant <code>{ex.summary.invariant}</code>
                    </span>
                  )}
                </span>
              )}
            </div>
            <button
              id={`example-${ex.key}`}
              className="ghost"
              aria-pressed={exampleKey === ex.key}
              aria-label={`Use ${ex.label}`}
              onClick={() => pickExample(ex.key)}
              disabled={disabled}
            >
              {exampleKey === ex.key ? "Selected" : "Use example"}
            </button>
          </li>
        ))}
      </ul>

      <div className="json-head">
        <label htmlFor="scenario-text">Scenario JSON (paste or edit)</label>
        {fileName && <span className="small muted">From {fileName}</span>}
      </div>
      <textarea
        id="scenario-text"
        value={text}
        onChange={(e) => {
          setText(e.target.value);
          if (fieldError) setError(null);
        }}
        rows={14}
        spellCheck={false}
        disabled={disabled}
        aria-invalid={fieldError ? true : undefined}
        aria-describedby={fieldError ? "scenario-error" : undefined}
      />
      {fieldError && (
        <div id="scenario-error" className="field-error" role="alert">
          <strong>{fieldError.code}</strong>
          <p>{fieldError.message}</p>
          {fieldError.field && <p className="small">Field: <code>{fieldError.field}</code></p>}
          {fieldError.correlation_id && <p className="small">correlation_id: {fieldError.correlation_id}</p>}
        </div>
      )}

      <div className="controls">
        <button className="primary" onClick={() => handleLoad()} disabled={busy || disabled}>
          {busy ? "Validating..." : "Validate & load scenario"}
        </button>
        <label htmlFor="scenario-upload" className="file-label">
          Upload file
          <input id="scenario-upload" type="file" accept=".json,application/json" onChange={handleUpload} disabled={disabled} />
        </label>
      </div>

      {error && error.code === "ENVIRONMENT_MISMATCH" && <EnvironmentMismatch error={error} onRepin={() => handleLoad(true)} repinBusy={busy} />}
    </section>
  );
}
