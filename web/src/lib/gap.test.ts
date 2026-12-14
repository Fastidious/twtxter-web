import { describe, expect, it } from "vitest";
import { gapAt } from "./gap";

describe("gapAt", () => {
  it("is the row after the one that went", () => {
    expect(gapAt(["a", "b", "c", "d"], "b", ["a", "c", "d"])).toBe(1);
  });
  it("skips others that went with it, and counts new ones", () => {
    expect(gapAt(["a", "b", "c", "d"], "b", ["new", "a", "d"])).toBe(2);
  });
  it("is the end when it was last", () => {
    expect(gapAt(["a", "b"], "b", ["a"])).toBe(1);
  });
  it("can't tell for a row it never saw, or an empty list", () => {
    expect(gapAt(["a"], "z", ["a"])).toBe(-1);
    expect(gapAt(["a"], "a", [])).toBe(-1);
  });
});
