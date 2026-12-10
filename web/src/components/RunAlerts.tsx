import type { ErrorView } from "../api";
import EnvironmentMismatch from "./EnvironmentMismatch";

interface Props {
  notice: string | null;
  error: ErrorView | null;
  onRepin?: () => void;
  repinBusy?: boolean;
}

export default function RunAlerts({ notice, error, onRepin, repinBusy }: Props) {
  return (
    <>
      {notice && (
        <div className="banner banner-warning" role="status">
          <p>{notice}</p>
        </div>
      )}
      {error && error.code === "ENVIRONMENT_MISMATCH" && (
        <EnvironmentMismatch error={error} onRepin={onRepin} repinBusy={repinBusy} />
      )}
      {error && error.code !== "ENVIRONMENT_MISMATCH" && (
        <div className={`banner ${error.code === "STAND_BUSY" ? "banner-warning" : "banner-error"}`} role="alert">
          <strong>{error.code}</strong>
          <p>{error.message}</p>
          {error.correlation_id && <p className="small muted">correlation_id: {error.correlation_id}</p>}
        </div>
      )}
    </>
  );
}
