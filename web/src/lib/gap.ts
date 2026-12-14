import { useRef } from "react";

/**
 * The row now in a gone one's place: the first after it that's still in the
 * list, or the end. -1 when there's no telling.
 */
export function gapAt(was: string[], gone: string, now: string[]): number {
  const i = was.indexOf(gone);
  if (i < 0 || !now.length) return -1;
  const at = new Map(now.map((k, n) => [k, n]));
  const next = was.slice(i + 1).find((k) => at.has(k));
  return next === undefined ? now.length : (at.get(next) as number);
}

/**
 * Where a list's selected row was, once it left the list (deleted, or its
 * author muted or unfollowed), for j and k to carry on from there; -1 while
 * it's in. Nothing is selected in its stead: a second press of the key that
 * took it out would reach someone else's twt.
 */
export function useGap(keys: string[], selected: string | undefined): number {
  const was = useRef<string[]>([]);
  const here = !selected || keys.includes(selected);
  // A list that empties starts over from its top.
  if (here || !keys.length) was.current = keys;
  return here ? -1 : gapAt(was.current, selected, keys);
}
