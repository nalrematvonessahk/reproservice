import type { ErrorView } from "../api";
import { msg, t } from "../i18n";

interface Props {
  error: ErrorView;
  onRepin?: () => void;
  repinBusy?: boolean;
}

const FIELD_LABELS: Record<string, string> = {
  compose_profile: msg("Compose profile"),
  seed_hash: msg("Seed hash"),
  checkout_timeout_ms: msg("Checkout timeout (ms)"),
};

function label(field: string): string {
  if (FIELD_LABELS[field]) return t(FIELD_LABELS[field]);
  if (field.startsWith("image_digests.")) return t("Image digest: {name}", { name: field.slice("image_digests.".length) });
  return field;
}

function value(v: string) {
  return v === "" ? <span className="muted">{t("(not set)")}</span> : <code>{v}</code>;
}

export default function EnvironmentMismatch({ error, onRepin, repinBusy = false }: Props) {
  const mismatches = error.mismatches ?? [];
  return (
    <div className="banner banner-warning" role="alert">
      <strong>{error.code}</strong>
      <p>{error.message}</p>
      {mismatches.length > 0 && (
        <table className="mismatch-table">
          <caption className="small muted">{t("Where the scenario version and this stand differ")}</caption>
          <thead>
            <tr>
              <th scope="col">{t("Field")}</th>
              <th scope="col">{t("Recorded in the scenario")}</th>
              <th scope="col">{t("This stand")}</th>
            </tr>
          </thead>
          <tbody>
            {mismatches.map((m) => (
              <tr key={m.field}>
                <th scope="row">{label(m.field)}</th>
                <td>{value(m.pinned)}</td>
                <td>{value(m.actual)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      {onRepin && (
        <>
          <p className="small">
            {t("Importing again creates a new scenario version pinned to this stand. Earlier runs stay with the version they used.")}
          </p>
          <button onClick={onRepin} disabled={repinBusy}>
            {repinBusy ? t("Importing...") : t("Import for this stand")}
          </button>
        </>
      )}
      {error.correlation_id && <p className="small muted">correlation_id: {error.correlation_id}</p>}
    </div>
  );
}
