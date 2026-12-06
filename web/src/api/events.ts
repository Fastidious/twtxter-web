import { useQueryClient } from "@tanstack/react-query";
import { useEffect, useSyncExternalStore } from "react";
import { toast } from "sonner";
import { reportPresence, TAB } from "@/lib/presence";
import { useFollowEdit } from "@/lib/ui";
import { setImportProgress } from "./feed";
import { patchTwtEverywhere, refreshReleased } from "./queries";
import type { Counts, FollowItem, HoldState, ImportProgress, ReadChange, Twt, TwtChanged, TwtsNew } from "./types.gen";

/**
 * Live updates from GET /api/events. New twts never push rows into a list
 * someone is reading: they grow a "N new twts" pill per view instead.
 */

type Pills = Record<string, number>;
let pills: Pills = {};
let hold: HoldState = { pending: 0, until: 0 };
const subs = new Set<() => void>();
const notify = () => {
  for (const fn of subs) fn();
};
const subscribe = (fn: () => void) => {
  subs.add(fn);
  return () => subs.delete(fn);
};

export function useNewCount(view: string) {
  return useSyncExternalStore(subscribe, () => pills[view] ?? 0);
}

export function clearNew(view: string) {
  if (pills[view]) {
    pills = { ...pills, [view]: 0 };
    notify();
  }
}

export function useHold() {
  return useSyncExternalStore(subscribe, () => hold);
}

export function setHold(h: HoldState) {
  hold = h;
  notify();
}

export function useLiveEvents(onMention?: (t: Twt) => void, enabled = true) {
  const qc = useQueryClient();
  const followEdit = useFollowEdit();
  useEffect(() => {
    if (!enabled) return;
    // The tab, so that the pod knows it's gone when the stream ends.
    const es = new EventSource(`/api/events?tab=${TAB}`);
    es.addEventListener("open", () => reportPresence());
    const on = <T>(name: string, fn: (data: T) => void) =>
      es.addEventListener(name, (e) => {
        try {
          fn(JSON.parse((e as MessageEvent).data) as T);
        } catch {}
      });

    on<TwtsNew>("twts.new", (d) => {
      const next = { ...pills };
      for (const v of d.views) next[v] = (next[v] ?? 0) + d.count;
      pills = next;
      notify();
      for (const id of d.feedIds) qc.invalidateQueries({ queryKey: ["feed", id] });
    });
    on<TwtChanged>("twt.updated", (d) => {
      if (d.twt) {
        patchTwtEverywhere(qc, d.hash, () => d.twt as Twt);
        // Edited: before the refetch below, which the old hash would miss.
        followEdit(d.hash, d.twt.hash);
      }
      qc.invalidateQueries({ queryKey: ["thread"] }); // opened at any twt of it
    });
    on<TwtChanged>("twt.deleted", () => {
      qc.invalidateQueries({ queryKey: ["thread"] }); // opened at any twt of it
      qc.invalidateQueries({ queryKey: ["list"] });
    });
    on<ReadChange>("read", (d) => {
      for (const h of d.hashes) patchTwtEverywhere(qc, h, (t) => ({ ...t, state: { ...t.state, read: d.read } }));
    });
    on<Counts>("counts", (c) => qc.setQueryData(["counts"], c));
    on<FollowItem>("feed.status", (f) => {
      // A feed fetched or peeked at: what shows it is out of date.
      for (const k of [["feed", f.feed.id], ["card", f.feed.id], ["discover"], ["following"]]) qc.invalidateQueries({ queryKey: k });
    });
    on<HoldState>("hold", (h) => {
      setHold(h);
      // None left: sent now, or the hold ended (in this tab or another).
      if (h.pending === 0) refreshReleased(qc);
    });
    on<ImportProgress>("import", (p) => {
      setImportProgress(p);
      if (p.stage === "done" || p.stage === "failed") {
        for (const k of ["profile", "list", "following", "counts", "feed"]) qc.invalidateQueries({ queryKey: [k] });
      }
    });
    on<Twt>("mention", (t) => {
      onMention?.(t);
      toast(`${t.feed.nick} mentioned you`, { description: t.snippet.slice(0, 120) });
    });
    return () => es.close();
  }, [qc, onMention, enabled, followEdit]);
}
