import type { Thread } from "@/api/types.gen";

/**
 * The hash each edit in this tab gave a twt, by the one it had. The hash
 * covers the text, so an edit gives a new one and the pod forgets the old.
 * The old one lives on here, though: in the address a conversation was
 * opened at, in the browser's history, and in what it shows.
 */
const edited = new Map<string, string>();

export function noteEdit(from: string, to: string) {
  if (from === to) return;
  // Edited back to what it said before: that hash is good again.
  edited.delete(to);
  edited.set(from, to);
}

/** The hash a twt goes by now. */
export function latest(hash: string): string {
  let h = hash;
  for (let next = edited.get(h); next; next = edited.get(h)) h = next;
  return h;
}

/** A conversation with one of its twts under its new hash. */
export function rehash(t: Thread, from: string, to: string): Thread {
  if (!t.nodes.some((n) => n.hash === from || n.parent === from)) return t;
  const re = (h: string) => (h === from ? to : h);
  return { ...t, root: re(t.root), nodes: t.nodes.map((n) => ({ ...n, hash: re(n.hash), parent: n.parent && re(n.parent) })) };
}
