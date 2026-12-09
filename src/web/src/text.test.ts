import { describe, expect, it } from "vitest";
import { middle } from "./text";

describe("middle", () => {
  it("leaves short values alone", () => {
    expect(middle("fault-1", 12)).toBe("fault-1");
  });

  it("keeps the head and the tail of a long id and stays within the limit", () => {
    const id = "ev-1796824620263920968-651";
    const short = middle(id, 15);
    expect(short).toHaveLength(15);
    expect(short.startsWith("ev-1796")).toBe(true);
    expect(short.endsWith("-651")).toBe(true);
    expect(short).toContain("…");
  });
});
