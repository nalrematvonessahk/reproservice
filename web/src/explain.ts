import type { Outcome, RunState } from "./types";
import { t } from "./i18n";

// Human-readable explanation shown under the status badge. The point (per
// docs/08-ux.md) is that a reader must be able to tell these states apart without
// having read the architecture doc first.
export function explainRun(state: RunState | null, outcome?: Outcome): string {
  switch (state) {
    case null:
      return t("Load a scenario and start a run to see results here.");
    case "VALIDATING":
      return t("Checking the scenario before touching the stand.");
    case "RESETTING":
      return t("Restoring the seed database and verifying the seed and service health checks (image digests are compared with the stand when the stand reports them).");
    case "READY":
      return t("Stand is reset and healthy; about to execute the checkout flow.");
    case "RUNNING":
      return t("Checkout flow is executing against the stand with the selected faults active.");
    case "ASSERTING":
      return t("Flow finished; the oracle is checking the invariant.");
    case "CANCELLED":
      return t("Run was cancelled by request before it reached a verdict. Not a pass, not a failure -- no verdict was produced.");
    case "INFRA_ERROR":
      return t("The stand itself failed (health check, reset, or container problem) -- this is NOT an invariant violation. No verdict about the invariant can be drawn from this run.");
    case "COMPLETED":
      switch (outcome) {
        case "PASS":
          return t("Flow completed and the invariant held. No violation detected under the active interventions.");
        case "ORIGINAL_FAILURE":
          return t("The invariant was violated, matching the scenario's declared invariant_id. This is the bug you configured the scenario to reproduce.");
        case "OTHER_FAILURE":
          return t("Something failed, but it does not match the scenario's declared invariant -- a different problem than the one being investigated.");
        case "TIMEOUT":
          return t("An expected interaction did not complete within the time budget. Distinct from the declared invariant violation unless it is itself the invariant being checked.");
        case "INAPPLICABLE":
          return t("An intervention was never applied: no request matched its selector, or a fault it depends on did not execute first. No verdict about the invariant can be drawn from this run.");
        default:
          return t("Run completed.");
      }
    default:
      return "";
  }
}

export function explainStopReason(reason: string): string {
  switch (reason) {
    case "minimal":
      return t("Every single-intervention removal from the accepted set was tried and each one failed to reproduce the original failure under the same conditions -- this is 1-minimal, not a claimed global minimum.");
    case "BUDGET_EXHAUSTED_RUNS":
      return t("Reduction stopped because it used all of the scenario's run budget before reaching a 1-minimal set. The result below is the best confirmed candidate found so far, not a final minimal set.");
    case "BUDGET_EXHAUSTED_SECONDS":
      return t("Reduction stopped because it used all of the scenario's time budget before reaching a 1-minimal set. The result below is the best confirmed candidate found so far, not a final minimal set.");
    case "UNSTABLE_ORIGINAL":
      return t("The full intervention set did not reproduce the original failure consistently (flaky), so reduction could not proceed safely.");
    case "ORIGINAL_NOT_REPRODUCED":
      return t("The active intervention set never reproduced ORIGINAL_FAILURE in the first place, so there is nothing to reduce.");
    case "CANCELLED":
      return t("Reduction was cancelled before it finished. The set below is the best candidate confirmed before the cancel, not a final result.");
    case "INFRA_ERROR":
      return t("The stand failed while a candidate was executing, so reduction stopped. This says nothing about which interventions matter.");
    default:
      return reason;
  }
}
