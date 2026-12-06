import { afterEach, describe, expect, it, vi } from "vitest";
import { ApiError, createScenario, describeError, parseErrorBody } from "./api";

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("environment pinning (FR07) on the wire", () => {
  it("keeps the mismatches of a 409 ENVIRONMENT_MISMATCH", () => {
    const body = parseErrorBody(
      409,
      "Conflict",
      JSON.stringify({
        code: "ENVIRONMENT_MISMATCH",
        message: "different environment",
        correlation_id: "corr-1",
        mismatches: [{ field: "seed_hash", pinned: "a", actual: "b" }, { nofield: true }],
      })
    );
    expect(body.mismatches).toEqual([{ field: "seed_hash", pinned: "a", actual: "b" }]);
  });

  it("leaves mismatches out of other errors", () => {
    const body = parseErrorBody(422, "", JSON.stringify({ code: "INVALID_SCENARIO", message: "x", correlation_id: "" }));
    expect(body).not.toHaveProperty("mismatches");
  });

  it("describeError carries the mismatches through", () => {
    const e = new ApiError(409, {
      code: "ENVIRONMENT_MISMATCH",
      message: "m",
      correlation_id: "c",
      mismatches: [{ field: "compose_profile", pinned: "a", actual: "b" }],
    });
    expect(describeError(e).mismatches).toEqual([{ field: "compose_profile", pinned: "a", actual: "b" }]);
  });

  it("imports with ?repin=true only when asked and returns the pinned environment", async () => {
    const env = { compose_profile: "p", seed_id: "s", seed_hash: "sha256:x", checkout_timeout_ms: 15000 };
    const f = vi.fn(async () => json({ schema_version: 1, version_id: "ver-1", scenario_id: "s", environment: env }));
    vi.stubGlobal("fetch", f);
    const plain = await createScenario({ id: "s" });
    await createScenario({ id: "s" }, { repin: true });
    expect(String((f.mock.calls as unknown[][])[0][0])).toMatch(/\/api\/scenarios$/);
    expect(String((f.mock.calls as unknown[][])[1][0])).toMatch(/\/api\/scenarios\?repin=true$/);
    expect(plain.environment).toEqual(env);
  });
});
