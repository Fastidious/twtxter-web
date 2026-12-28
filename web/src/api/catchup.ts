import type { Conversation, Twt } from "./types.gen";

type Item = Twt | Conversation;
type Pages<T> = { pages: { items: T[]; next?: string }[] };

const keyOf = (x: Item) => ("rootHash" in x ? x.rootHash : x.hash);

// A conversation is new to a list if it wasn't there, or if someone has
// replied since: it would sort higher now.
const moved = (was: Item, now: Item) => "activeAt" in was && "activeAt" in now && now.activeAt > was.activeAt;

const at = (x: Item) => ("rootHash" in x ? x.activeAt : x.createdAt);

// The viewer's own: a twt, or a conversation whose newest twt is theirs.
const own = (x: Item) => ("rootHash" in x ? x.latest?.state.own : x.state.own) === true;

/**
 * Brings a list someone may be reading up to date with a fresh first page
 * from the pod, without moving its rows: those in both take the pod's
 * version in place (a hold ended, a twt read elsewhere), and added counts
 * the ones it doesn't show yet, for the "N new twts" pill. The viewer's
 * own twts, written in another tab or on another device, aren't news to
 * them: the pod doesn't announce those either. Nor is one further down than
 * the list has loaded, which it comes to on scrolling: Unread's first page
 * reaches there once some of its rows are read.
 */
export function mergeFresh<T extends Item, D extends Pages<T>>(data: D, fresh: T[]): { data: D; added: number } {
  const now = new Map(fresh.map((x) => [keyOf(x), x]));
  const had = new Map<string, T>();
  for (const p of data.pages) for (const x of p.items) had.set(keyOf(x), x);
  const end = data.pages.at(-1)?.next ? data.pages.flatMap((p) => p.items).at(-1) : undefined;
  let added = 0;
  for (const [k, x] of now) {
    const was = had.get(k);
    if ((!was || moved(was, x)) && !own(x) && !(end && at(x) < at(end))) added++;
  }
  let changed = false;
  const pages = data.pages.map((p) => {
    let touched = false;
    const items = p.items.map((x) => {
      const y = now.get(keyOf(x));
      if (!y || JSON.stringify(y) === JSON.stringify(x)) return x;
      touched = true;
      return y;
    });
    if (!touched) return p;
    changed = true;
    return { ...p, items };
  });
  return { data: changed ? { ...data, pages } : data, added };
}
