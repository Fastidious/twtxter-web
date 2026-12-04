import { describe, expect, it } from "vitest";
import type { Thread } from "@/api/types.gen";
import { db } from "@/mocks/db";
import { layout, litRails, MAX_DEPTH, pathTo, type Row } from "./layout";

// Every conversation in the fixture snapshot, biggest first.
function threads(): Thread[] {
  const roots = new Set<string>();
  for (const t of db.list("timeline").items) roots.add(t.root || t.hash);
  for (const t of db.list("pod").items) roots.add(t.root || t.hash);
  return [...roots].map((h) => db.thread(h)).sort((a, b) => b.nodes.length - a.nodes.length);
}

const twtRows = (rows: Row[]) => rows.filter((r): r is Extract<Row, { kind: "twt" }> => r.kind === "twt");

describe("thread layout", () => {
  const all = threads();

  it("has a deep, branched fixture thread to draw", () => {
    const deep = all[0];
    expect(deep).toBeDefined();
    expect(Math.max(...(deep?.nodes ?? []).map((n) => n.depth))).toBeGreaterThan(MAX_DEPTH);
  });

  it("accounts for every node: drawn, or hidden behind a zoom row", () => {
    for (const t of all) {
      const rows = layout(t.nodes, { folded: new Set() });
      const drawn = twtRows(rows).length;
      const hidden = rows.reduce((s, r) => s + (r.kind === "more" ? r.hidden : 0), 0);
      expect(drawn + hidden).toBe(t.nodes.length);
      expect(Math.max(...twtRows(rows).map((r) => r.depth))).toBeLessThanOrEqual(MAX_DEPTH);
    }
  });

  it("gives each reply exactly one elbow, from the level above it", () => {
    for (const t of all) {
      for (const r of twtRows(layout(t.nodes, { folded: new Set() }))) {
        const elbows = r.rails.filter((x) => x.kind === "elbow");
        if (r.depth === 0) {
          expect(elbows).toHaveLength(0);
          continue;
        }
        expect(elbows).toHaveLength(1);
        expect(elbows[0]?.level).toBe(r.depth - 1);
        expect(elbows[0]?.owner).toBe(r.node.parent);
        for (const x of r.rails) expect(x.level).toBeLessThanOrEqual(r.depth);
      }
    }
  });

  it("joins every zoom row to the reply above it", () => {
    let seen = 0;
    for (const t of all) {
      const rows = layout(t.nodes, { folded: new Set() });
      rows.forEach((r, i) => {
        if (r.kind !== "more") return;
        seen++;
        const above = rows[i - 1];
        expect(above?.kind === "twt" && above.node.hash === r.node.hash).toBe(true);
        expect(above?.rails.some((x) => x.kind === "kids" && x.level === r.depth - 1)).toBe(true);
      });
    }
    expect(seen).toBeGreaterThan(0);
  });

  it("runs a through rail only while a later sibling is still to come", () => {
    for (const t of all) {
      const rows = twtRows(layout(t.nodes, { folded: new Set() }));
      rows.forEach((r, i) => {
        for (const x of r.rails.filter((x) => x.kind === "through")) {
          // Some later row must hang off the same owner at the next level.
          const later = rows.slice(i + 1).some((o) => o.depth === x.level + 1 && o.node.parent === x.owner);
          expect(later, `${r.node.hash} level ${x.level}`).toBe(true);
        }
      });
    }
  });

  it("folds a node's replies away and counts them", () => {
    const t = all[0] as Thread;
    const root = t.nodes[0]?.hash as string;
    const rows = layout(t.nodes, { folded: new Set([root]) });
    expect(rows).toHaveLength(1);
    expect(rows[0]?.kind === "twt" && rows[0].folded).toBe(t.nodes.length - 1);
  });

  it("zooms into a deep branch, drawing it from the top", () => {
    const t = all[0] as Thread;
    const deep = t.nodes.find((n) => n.depth === MAX_DEPTH + 1) ?? t.nodes[t.nodes.length - 1];
    const zoom = pathTo(t.nodes, deep?.hash ?? "")[2]?.hash as string;
    const rows = twtRows(layout(t.nodes, { zoom, folded: new Set() }));
    expect(rows[0]?.node.hash).toBe(zoom);
    expect(rows[0]?.depth).toBe(0);
    expect(rows.some((r) => r.node.hash === deep?.hash)).toBe(true);
  });

  it("lights the path to the focused reply, and nothing past it", () => {
    const t = all[0] as Thread;
    const rows = layout(t.nodes, { folded: new Set() });
    const drawn = twtRows(rows);
    const target = drawn.reduce((a, b) => (b.depth > a.depth ? b : a));
    const lit = litRails(rows, target.node.hash);
    const at = rows.indexOf(target);
    const elbow = target.rails.find((x) => x.kind === "elbow");
    expect(elbow && lit(elbow, at)).toBe(1);
    // Rows after the target never light.
    rows.slice(at + 1).forEach((r, i) => {
      for (const x of r.rails) expect(lit(x, at + 1 + i)).toBe(0);
    });
    // The root's rail into its first reply lights when the path goes through it.
    const kids = rows[0]?.rails.find((x) => x.kind === "kids");
    expect(kids && lit(kids, 0)).toBe(2);
  });
});
