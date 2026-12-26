import { describe, expect, it } from "vitest";
import type { Thread } from "@/api/types.gen";
import { latest, noteEdit, rehash } from "./edits";

describe("edits", () => {
  it("follows a twt through its edits", () => {
    noteEdit("a1", "a2");
    noteEdit("a2", "a3");
    expect(latest("a1")).toBe("a3");
    expect(latest("a3")).toBe("a3");
    expect(latest("other")).toBe("other");
  });

  it("follows one edited back to what it said", () => {
    noteEdit("b1", "b2");
    noteEdit("b2", "b1");
    expect(latest("b2")).toBe("b1");
    expect(latest("b1")).toBe("b1");
  });

  it("puts a twt's new hash in its conversation", () => {
    const t = {
      root: "r",
      nodes: [
        { hash: "r", depth: 0 },
        { hash: "x", parent: "r", depth: 1 },
        { hash: "y", parent: "x", depth: 2 },
      ],
    } as unknown as Thread;
    expect(rehash(t, "x", "x2").nodes.map((n) => [n.hash, n.parent])).toEqual([
      ["r", undefined],
      ["x2", "r"],
      ["y", "x2"],
    ]);
    expect(rehash(t, "r", "r2").root).toBe("r2");
    expect(rehash(t, "elsewhere", "e2")).toBe(t);
  });
});
