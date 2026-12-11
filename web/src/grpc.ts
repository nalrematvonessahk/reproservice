import type { RunEvent } from "./types";

// Canonical gRPC status code names (google.golang.org/grpc/codes), used to show the
// grpc_error action and the grpc_status of events on gRPC routes (FR15).
const CODE_NAMES = [
  "OK",
  "CANCELLED",
  "UNKNOWN",
  "INVALID_ARGUMENT",
  "DEADLINE_EXCEEDED",
  "NOT_FOUND",
  "ALREADY_EXISTS",
  "PERMISSION_DENIED",
  "RESOURCE_EXHAUSTED",
  "FAILED_PRECONDITION",
  "ABORTED",
  "OUT_OF_RANGE",
  "UNIMPLEMENTED",
  "INTERNAL",
  "UNAVAILABLE",
  "DATA_LOSS",
  "UNAUTHENTICATED",
];

export function grpcCodeName(code: number | undefined): string {
  if (code === undefined) return "error";
  return CODE_NAMES[code] ?? `code ${code}`;
}

// statusText is the status shown for an event: the gRPC status on a gRPC route, the
// HTTP status otherwise, or "" when the event has neither.
export function statusText(ev: Pick<RunEvent, "status_code" | "grpc_status">): string {
  if (ev.grpc_status !== undefined && ev.grpc_status !== null) return `gRPC ${grpcCodeName(ev.grpc_status)}`;
  return ev.status_code ? String(ev.status_code) : "";
}
