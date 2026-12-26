import { useLocation, useNavigate, useRouter } from "@tanstack/react-router";
import { useMemo, useRef } from "react";
import type { Thread, ThreadNode } from "@/api/types.gen";
import { latest } from "@/lib/edits";
import { MAX_DEPTH, pathTo } from "./layout";

declare module "@tanstack/react-router" {
  interface HistoryState {
    /** The twt a conversation is zoomed into; its root is the whole of it. */
    zoom?: string;
    /** Zoomed in from here: what the entry before this one is zoomed into. */
    over?: string;
  }
}

/**
 * What a conversation opened at a twt is zoomed into: the root, or for a
 * deep reply, far enough down to draw it.
 */
export function openingZoom(nodes: ThreadNode[], target: string): string | undefined {
  const path = pathTo(nodes, target);
  const depth = path.length - 1;
  return depth < MAX_DEPTH ? undefined : path[depth - (MAX_DEPTH - 1)]?.hash;
}

/**
 * How to go from one zoom to another. Zooming in adds one step to the
 * history, however far in it then goes, so that Back leads out to where it
 * started; going there by any other way takes that step back.
 */
export function zoomStep(nodes: ThreadNode[], at: { zoom: string; over?: string }, to: string): "none" | "back" | "push" | "replace" {
  if (to === at.zoom) return "none";
  if (at.over !== undefined) return to === at.over ? "back" : "replace";
  return pathTo(nodes, to).some((n) => n.hash === at.zoom) ? "push" : "replace";
}

/**
 * The twt a conversation is zoomed into, kept in the history entry: Back
 * and the phone's back gesture zoom out before they leave, and a reload
 * stays put. hash is the one in the address.
 */
export function useZoom(thread: Thread, hash: string) {
  const router = useRouter();
  const navigate = useNavigate();
  const { nodes, root } = thread;
  const target = latest(hash);

  // While another page loads, the location is that page's already: what
  // this one shows stays as it was.
  const here = useLocation({ select: (l) => l.pathname.endsWith(`/${hash}`) });
  const state = { zoom: useLocation({ select: (l) => l.state.zoom }), over: useLocation({ select: (l) => l.state.over }) };
  const kept = useRef(state);
  if (here) kept.current = state;

  // Set by where it was opened: replies that come in later don't move it.
  // biome-ignore lint/correctness/useExhaustiveDependencies: once per twt opened
  const opening = useMemo(() => openingZoom(nodes, target), [target]);
  const asked = kept.current.zoom;
  const want = latest(asked ?? opening ?? root);
  const zoom = nodes.some((n) => n.hash === want) ? want : root;
  const over = kept.current.over === undefined ? undefined : latest(kept.current.over);

  const zoomTo = (to: string) => {
    const step = zoomStep(nodes, { zoom, over }, to);
    if (step === "none") return;
    if (step === "back") return router.history.back();
    const replace = step === "replace";
    // Zoomed in, the twt is at the top; the whole conversation scrolls to
    // the one it was zoomed into.
    navigate({ to: ".", state: { zoom: to, over: replace ? over : zoom }, replace, resetScroll: to !== root });
  };
  return { zoom, zoomTo, over, asked: asked !== undefined };
}
