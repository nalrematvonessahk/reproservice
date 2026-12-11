import type { Intervention, Run, RunEvent } from "./types";
import { isTerminalState } from "./types";
import { runStart } from "./lanes";
import { grpcCodeName, statusText } from "./grpc";

export type ChainKind = "fault" | "response" | "retry" | "outcome";

export interface ChainStep {
  kind: ChainKind;
  title: string;
  ref: string;
  eventId?: string;
  breach?: boolean;
}

export function actionLabel(iv: Intervention | undefined): string {
  if (!iv) return "Injected fault";
  switch (iv.action.type) {
    case "delay":
      return `Delay ${iv.action.delay_ms ?? 0} ms`;
    case "http_error":
      return `Return HTTP ${iv.action.status_code ?? "error"}`;
    case "drop_response_after_success":
      return "Drop response after success";
    case "grpc_error":
      return `Return gRPC ${grpcCodeName(iv.action.grpc_code)}`;
    default:
      return String(iv.action.type);
  }
}

function sameCall(a: RunEvent, b: RunEvent): boolean {
  return (
    a.logical_operation === b.logical_operation &&
    a.source === b.source &&
    a.target === b.target &&
    a.method === b.method &&
    a.normalized_path === b.normalized_path
  );
}

function outcomeStep(run: Run | null, invariantId: string): ChainStep | null {
  if (!run || !isTerminalState(run.state)) return null;
  if (run.state === "COMPLETED" && run.outcome === "ORIGINAL_FAILURE") {
    return { kind: "outcome", title: `Invariant ${invariantId} violated`, ref: `run ${run.run_id}`, breach: true };
  }
  if (run.state === "COMPLETED" && run.outcome === "PASS") {
    return { kind: "outcome", title: `Invariant ${invariantId} held`, ref: `run ${run.run_id}` };
  }
  const word = run.state === "COMPLETED" ? run.outcome || "COMPLETED" : run.state;
  return { kind: "outcome", title: `Run ended with ${word}`, ref: `run ${run.run_id}` };
}

export function buildCauseChain(
  selected: RunEvent | null,
  events: RunEvent[],
  interventions: Intervention[],
  run: Run | null,
  invariantId: string
): ChainStep[] {
  if (!selected) return [];
  const fault = selected.action_id && selected.result !== "held"
    ? selected
    : events.find((e) => e.parent_event_id === selected.event_id && !!e.action_id) ?? null;
  if (!fault) return [];

  const start = runStart(events);
  const when = (e: RunEvent) => `${e.event_id} at ${e.monotonic_offset_ms - start} ms`;
  const iv = interventions.find((i) => i.id === fault.action_id);
  const steps: ChainStep[] = [
    {
      kind: "fault",
      title: `${actionLabel(iv)} on ${fault.source} to ${fault.target}`,
      ref: when(fault),
      eventId: fault.event_id,
    },
  ];

  const parent = fault.parent_event_id ? events.find((e) => e.event_id === fault.parent_event_id) : undefined;
  if (parent) {
    const status = statusText(parent) ? `${statusText(parent)} ` : "";
    steps.push({
      kind: "response",
      title:
        fault.result === "dropped"
          ? `${status}response from ${parent.target} never reached ${parent.source}`
          : `${status}response from ${parent.target}`,
      ref: when(parent),
      eventId: parent.event_id,
    });
  }

  const later = events
    .filter(
      (e) =>
        sameCall(e, fault) &&
        e.attempt > fault.attempt &&
        e.monotonic_offset_ms >= fault.monotonic_offset_ms
    )
    .sort((a, b) => a.monotonic_offset_ms - b.monotonic_offset_ms || a.attempt - b.attempt)
    .filter((e, i, all) => all.findIndex((o) => o.attempt === e.attempt) === i);
  for (const r of later) {
    steps.push({
      kind: "retry",
      title: `Attempt ${r.attempt} of ${r.method} ${r.normalized_path} sent to ${r.target}`,
      ref: when(r),
      eventId: r.event_id,
    });
  }

  const outcome = outcomeStep(run, invariantId);
  if (outcome) steps.push(outcome);
  return steps;
}
