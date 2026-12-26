import { describe, expect, it } from "vitest";
import type { ThreadNode } from "@/api/types.gen";
import { openingZoom, zoomStep } from "./zoom";

// r ─ a ─ b ─ c ─ d ─ e, and s under r.
const nodes = [["r"], ["a", "r"], ["b", "a"], ["c", "b"], ["d", "c"], ["e", "d"], ["s", "r"]].map(([hash, parent]) => ({
  hash,
  parent,
})) as unknown as ThreadNode[];

describe("a conversation's zoom", () => {
  it("opens whole, but for a reply too deep to draw", () => {
    expect(openingZoom(nodes, "r")).toBeUndefined();
    expect(openingZoom(nodes, "c")).toBeUndefined();
    expect(openingZoom(nodes, "d")).toBe("a");
    expect(openingZoom(nodes, "e")).toBe("b");
    expect(openingZoom(nodes, "nowhere")).toBeUndefined();
  });

  it("adds one step to the history, however far in it goes", () => {
    expect(zoomStep(nodes, { zoom: "r" }, "b")).toBe("push");
    expect(zoomStep(nodes, { zoom: "b", over: "r" }, "d")).toBe("replace");
    expect(zoomStep(nodes, { zoom: "d", over: "r" }, "a")).toBe("replace");
    expect(zoomStep(nodes, { zoom: "d", over: "r" }, "d")).toBe("none");
  });

  it("goes back out the way it came in", () => {
    expect(zoomStep(nodes, { zoom: "d", over: "r" }, "r")).toBe("back");
    expect(zoomStep(nodes, { zoom: "e", over: "b" }, "b")).toBe("back");
  });

  it("leaves no step behind when it opened zoomed in", () => {
    expect(zoomStep(nodes, { zoom: "b" }, "a")).toBe("replace");
    expect(zoomStep(nodes, { zoom: "b" }, "r")).toBe("replace");
    expect(zoomStep(nodes, { zoom: "b" }, "e")).toBe("push");
  });
});
