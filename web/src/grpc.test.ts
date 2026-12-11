import { describe, expect, it } from "vitest";
import { grpcCodeName, statusText } from "./grpc";
import { actionLabel } from "./chain";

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
