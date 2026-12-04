import type { ThreadNode } from "@/api/types.gen";

/** Branches deeper than this collapse into a row you zoom into (twtxter's rule). */
export const MAX_DEPTH = 4;

// owner is the node at that level whose replies the rail connects; ink is
// its author's color seed.
export type Rail =
  | { kind: "through"; level: number; owner: string; ink: number } // a sibling further down: the line passes this row
  | { kind: "elbow"; level: number; owner: string; ink: number; continues: boolean } // into this node
  | { kind: "kids"; level: number; owner: string; ink: number }; // from this node to its first child

export type Row =
  | { kind: "twt"; node: ThreadNode; depth: number; rails: Rail[]; folded: number; childCount: number }
  | { kind: "more"; node: ThreadNode; depth: number; rails: Rail[]; hidden: number };

/**
 * Lays a thread out as rows with guide rails. Nodes come in depth-first
 * order. zoom makes a deep node the top of the view; folded hides the
 * replies under the nodes it names. Every rail is tinted with the color of
 * the author being answered, so a branch reads as one conversation.
 */
export function layout(nodes: ThreadNode[], opts: { zoom?: string; folded: Set<string> }): Row[] {
  const byHash = new Map(nodes.map((n) => [n.hash, n]));
  const kids = new Map<string, ThreadNode[]>();
  for (const n of nodes) {
    if (n.parent) {
      const k = kids.get(n.parent) ?? [];
      k.push(n);
      kids.set(n.parent, k);
    }
  }
  const seedOf = (h: string) => byHash.get(h)?.twt?.feed.colorSeed ?? 0;
  const size = (h: string): number => (kids.get(h) ?? []).reduce((s, k) => s + 1 + size(k.hash), 0);

  const top = (opts.zoom && byHash.get(opts.zoom)) || nodes[0];
  if (!top) return [];
  const rows: Row[] = [];

  // through[k] says the rail at level k continues past the current row.
  const walk = (n: ThreadNode, depth: number, through: boolean[], last: boolean) => {
    const rails: Rail[] = [];
    for (let k = 0; k < depth - 1; k++) {
      if (through[k]) {
        const owner = ancestorAt(n, depth, k);
        rails.push({ kind: "through", level: k, owner, ink: seedOf(owner) });
      }
    }
    if (depth > 0) {
      const owner = n.parent ?? "";
      rails.push({ kind: "elbow", level: depth - 1, owner, ink: seedOf(owner), continues: !last });
    }
    const children = kids.get(n.hash) ?? [];
    const folded = opts.folded.has(n.hash);
    if (depth >= MAX_DEPTH && children.length && !folded) {
      // Too deep to draw: a row that zooms into this branch, joined to n
      // like any child.
      rails.push({ kind: "kids", level: depth, owner: n.hash, ink: seedOf(n.hash) });
      rows.push({ kind: "twt", node: n, depth, rails, folded: 0, childCount: children.length });
      rows.push({
        kind: "more",
        node: n,
        depth: depth + 1,
        rails: [
          // through has one entry per level above n; its last says whether
          // n has siblings below, so its rail runs past this row too.
          ...through.slice(0, depth).flatMap((t, k): Rail[] => {
            const owner = ancestorAt(n, depth, k);
            return t ? [{ kind: "through", level: k, owner, ink: seedOf(owner) }] : [];
          }),
          { kind: "elbow", level: depth, owner: n.hash, ink: seedOf(n.hash), continues: false },
        ],
        hidden: size(n.hash),
      });
      return;
    }
    if (children.length && !folded) rails.push({ kind: "kids", level: depth, owner: n.hash, ink: seedOf(n.hash) });
    rows.push({ kind: "twt", node: n, depth, rails, folded: folded ? size(n.hash) : 0, childCount: children.length });
    if (folded) return;
    children.forEach((c, i) => {
      const isLast = i === children.length - 1;
      walk(c, depth + 1, [...through.slice(0, depth), !isLast], isLast);
    });
  };

  // The ancestor of n at level k (0 is the top of the view).
  const ancestorAt = (n: ThreadNode, depth: number, k: number): string => {
    let h = n.hash;
    for (let d = depth; d > k; d--) h = byHash.get(h)?.parent ?? h;
    return h;
  };

  walk(top, 0, [], true);
  return rows;
}

/** 0: not lit; 1: lit into this row's node but not past it; 2: lit through the row. */
export type Lit = 0 | 1 | 2;

/**
 * Which rails light up for the path from the top of the view to the
 * focused node: at each level, from the ancestor down to the elbow into the
 * next one on the path, and no further.
 */
export function litRails(rows: Row[], focus: string | undefined): (rail: Rail, row: number) => Lit {
  if (!focus) return () => 0;
  const at = new Map<string, number>();
  rows.forEach((r, i) => {
    if (r.kind === "twt") at.set(r.node.hash, i);
  });
  const focusRow = at.get(focus);
  if (focusRow === undefined) return () => 0;
  // Walk up from the focus to collect (owner, row where its lit rail ends).
  const until = new Map<string, number>();
  const byHash = new Map(rows.flatMap((r) => (r.kind === "twt" ? [[r.node.hash, r.node] as const] : [])));
  let h: string | undefined = focus;
  while (h) {
    const n = byHash.get(h);
    const parent = n?.parent;
    if (!parent || !at.has(parent)) break;
    until.set(parent, at.get(h) ?? 0);
    h = parent;
  }
  return (rail, row) => {
    const end = until.get(rail.owner);
    if (end === undefined || row < (at.get(rail.owner) ?? 0) || row > end) return 0;
    return row === end ? 1 : 2;
  };
}

/** The path from the root to a node, for breadcrumbs. */
export function pathTo(nodes: ThreadNode[], hash: string): ThreadNode[] {
  const byHash = new Map(nodes.map((n) => [n.hash, n]));
  const out: ThreadNode[] = [];
  let n = byHash.get(hash);
  while (n) {
    out.unshift(n);
    n = n.parent ? byHash.get(n.parent) : undefined;
  }
  return out;
}
