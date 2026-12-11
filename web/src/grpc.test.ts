import { describe, expect, it } from "vitest";
import { grpcCodeName, statusText } from "./grpc";
import { actionLabel } from "./chain";
import { buildLaneModel } from "./lanes";
import { ev } from "./fixtures";

describe("gRPC statuses (FR15)", () => {
  it("names the codes and keeps unknown ones readable", () => {
    expect(grpcCodeName(0)).toBe("OK");
    expect(grpcCodeName(14)).toBe("UNAVAILABLE");
    expect(grpcCodeName(16)).toBe("UNAUTHENTICATED");
    expect(grpcCodeName(42)).toBe("code 42");
  });

  it("shows the gRPC status on gRPC routes, including OK, and the HTTP status otherwise", () => {
    expect(statusText({ status_code: 200, grpc_status: 0 })).toBe("gRPC OK");
    expect(statusText({ status_code: 200, grpc_status: 14 })).toBe("gRPC UNAVAILABLE");
    expect(statusText({ status_code: 503 })).toBe("503");
    expect(statusText({})).toBe("");
  });

  it("labels a grpc_error intervention with its code", () => {
    const iv = {
      id: "f",
      selector: { logical_operation: "t", source: "transfer", target: "ledger", method: "POST", normalized_path: "/ledger.v1.LedgerService/Debit", attempt: 1 },
      action: { type: "grpc_error" as const, grpc_code: 14 },
      depends_on: [],
    };
    expect(actionLabel(iv)).toBe("Return gRPC UNAVAILABLE");
  });
});

describe("gRPC statuses in the lanes (FR15)", () => {
  it("labels a dropped gRPC response with its gRPC status, not the HTTP/2 200", () => {
    const events = [
      ev("g1", { target: "ledger", phase: "response", status_code: 200, grpc_status: 0, monotonic_offset_ms: 10 }),
      ev("g2", { target: "ledger", phase: "fault", result: "dropped", action_id: "drop-debit", parent_event_id: "g1", status_code: 200, grpc_status: 0, monotonic_offset_ms: 11 }),
      ev("g3", { target: "ledger", phase: "fault", result: "faulted", action_id: "decoy", status_code: 200, grpc_status: 14, monotonic_offset_ms: 12 }),
    ];
    const m = buildLaneModel(events, []);
    expect(m.marks.find((x) => x.eventId === "g2")!.text).toBe("gRPC OK dropped");
    expect(m.marks.find((x) => x.eventId === "g3")!.text).toBe("gRPC UNAVAILABLE");
  });
});
