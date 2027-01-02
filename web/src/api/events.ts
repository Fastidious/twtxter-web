import { type InfiniteData, type QueryClient, useQueryClient } from "@tanstack/react-query";
import { useRouter } from "@tanstack/react-router";
import { useEffect, useRef, useSyncExternalStore } from "react";
import { toast } from "sonner";
import { reportPresence, TAB } from "@/lib/presence";
import { useFollowEdit } from "@/lib/ui";
import { mergeFresh } from "./catchup";
import { api } from "./client";
import { setImportProgress } from "./feed";
import { dropFromUnread, listPath, patchTwtEverywhere, refetchLists, refreshReleased } from "./queries";
import type {
  Conversation,
  Counts,
  FollowItem,
  HoldState,
  ImportProgress,
  Mention,
  Page,
  ReadChange,
  Twt,
  TwtChanged,
  TwtsNew,
} from "./types.gen";

/**
 * Live updates from GET /api/events. New twts never push rows into a list
 * someone is reading: they grow a "N new twts" pill per view instead.
 *
 * What the stream misses while it's down (the phone slept, the network
 * dropped, the pod restarted) is caught up when it's back: see catchUp.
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

// The pill only grows: twts.new events already counted may be among them.
function atLeastNew(view: string, n: number) {
  if ((pills[view] ?? 0) >= n) return;
  pills = { ...pills, [view]: n };
  notify();
}

// A list's pill: the timeline's covers its conversations too, and the
// pod's its own.
const pillOf = (list: string) => (list === "conversations" ? "timeline" : list === "pod-conversations" ? "pod" : list);

// The other list a pill covers: Latest's Conversations, and back.
const otherOf: Record<string, string> = {
  timeline: "conversations",
  conversations: "timeline",
  pod: "pod-conversations",
  "pod-conversations": "pod",
};

/**
 * A list fetched again from its top (after posting, back in a view whose
 * rows went stale) shows the twts its pill counted, so the pill goes; the
 * other list it covers asks again when next shown, not to lose them.
 */
export function usePillsFollowLists() {
  const qc = useQueryClient();
  useEffect(
    () =>
      qc.getQueryCache().subscribe((e) => {
        // A page further down (fetchMore) leaves the top as it was.
        if (e.type !== "updated" || e.action.type !== "fetch" || e.action.meta?.fetchMore) return;
        const [kind, list] = e.query.queryKey;
        if (kind !== "list" || typeof list !== "string" || !pills[pillOf(list)]) return;
        clearNew(pillOf(list));
        const other = otherOf[list];
        if (other) void qc.invalidateQueries({ queryKey: ["list", other], refetchType: "none" });
      }),
    [qc],
  );
}

/**
 * Unread keeps the twts read since it was opened, so that no row goes while
 * someone reads the list, nor on the way back from a conversation. Opened
 * anew, from the menu or by its key, it starts over with what's unread.
 */
export function useUnreadStartsOver() {
  const qc = useQueryClient();
  const router = useRouter();
  useEffect(
    () =>
      router.history.subscribe(({ location, action }) => {
        if (action.type === "PUSH" && location.pathname === "/unread") void qc.resetQueries({ queryKey: ["list", "unread"] });
      }),
    [qc, router],
  );
}

// Never stale: the session, @nick suggestions, a reply's prefilled text.
const keep = new Set(["session", "nicks", "reply"]);

let caughtUp = 0;

/**
 * After the stream was down, what it missed. A list on screen keeps its
 * rows, which change in place, and the twts it doesn't show yet grow its
 * pill; everything else asks the pod again (only what's on screen at once,
 * the rest when next shown). Unread keeps its rows off screen too, for the
 * way back from a conversation.
 */
export async function catchUp(qc: QueryClient) {
  if (Date.now() - caughtUp < 5_000) return; // back and reconnected: one catch-up
  caughtUp = Date.now();
  void qc.invalidateQueries({ predicate: (q) => q.queryKey[0] === "list" && q.queryKey[1] !== "unread", refetchType: "none" });
  void qc.invalidateQueries({ predicate: (q) => q.queryKey[0] !== "list" && !keep.has(String(q.queryKey[0])) });
  await Promise.all(
    qc
      .getQueryCache()
      .findAll({ queryKey: ["list"] })
      .filter((q) => q.isActive() || q.queryKey[1] === "unread")
      .map(async (q) => {
        const list = String(q.queryKey[1]);
        if (!q.state.data) return;
        let fresh: Page<Twt | Conversation>;
        try {
          fresh = await api<Page<Twt | Conversation>>(listPath(list));
        } catch {
          caughtUp = 0; // the network isn't back yet: the stream's return tries again
          return;
        }
        const data = qc.getQueryData<InfiniteData<Page<Twt | Conversation>>>(q.queryKey);
        if (!data) return;
        const merged = mergeFresh(data, fresh.items);
        if (merged.data !== data) qc.setQueryData(q.queryKey, merged.data);
        if (merged.added) atLeastNew(pillOf(list), merged.added);
      }),
  );
}

/**
 * Pulled down to refresh: everything on screen asks the pod again, and the
 * lists start over from their top, the new twts in them.
 */
export async function refreshNow(qc: QueryClient) {
  caughtUp = Date.now();
  for (const q of qc.getQueryCache().findAll({ queryKey: ["list"], type: "active" })) {
    clearNew(pillOf(String(q.queryKey[1])));
    // Only the first page again: the pages below are out of sight.
    qc.setQueryData<InfiniteData<unknown>>(q.queryKey, (d) => d && { pages: d.pages.slice(0, 1), pageParams: d.pageParams.slice(0, 1) });
  }
  await qc.invalidateQueries({ predicate: (q) => !keep.has(String(q.queryKey[0])) });
}

// The pod pings every 25 seconds; a stream silent for longer than this
// died without saying so (a network that changed under it), and is
// opened again.
const silence = 60_000;

// Back in view after this long, the app catches up, in case the stream
// missed something without dropping.
const away = 30_000;

export function useHold() {
  return useSyncExternalStore(subscribe, () => hold);
}

export function setHold(h: HoldState) {
  hold = h;
  notify();
}

/**
 * A reader, signed out, has no stream: back in view after a while, the
 * app catches up all the same, the new twts in the pill.
 */
export function useCatchUpWhenBack(enabled: boolean) {
  const qc = useQueryClient();
  useEffect(() => {
    if (!enabled) return;
    let hiddenAt = 0;
    const visibility = () => {
      if (document.visibilityState === "hidden") {
        hiddenAt = Date.now();
        return;
      }
      const gone = hiddenAt ? Date.now() - hiddenAt : 0;
      hiddenAt = 0;
      if (gone >= away) void catchUp(qc);
    };
    document.addEventListener("visibilitychange", visibility);
    return () => document.removeEventListener("visibilitychange", visibility);
  }, [qc, enabled]);
}

export function useLiveEvents(onMention?: (t: Twt) => void, enabled = true) {
  const qc = useQueryClient();
  const followEdit = useFollowEdit();
  // Whether a stream was open before: opening another means catching up.
  const before = useRef(false);
  useEffect(() => {
    if (!enabled) return;
    let es: EventSource | undefined;
    let heard = 0; // when the stream last said anything
    let pings = false; // older pods, and the prototype's mock, don't
    let tries = 0;
    let retry: ReturnType<typeof setTimeout> | undefined;
    let hiddenAt = 0;

    const connect = () => {
      clearTimeout(retry);
      es?.close();
      // The tab, so that the pod knows it's gone when the stream ends.
      const s = new EventSource(`/api/events?tab=${TAB}`);
      es = s;
      heard = Date.now();
      s.addEventListener("open", () => {
        tries = 0;
        heard = Date.now();
        reportPresence();
        if (before.current) void catchUp(qc);
        before.current = true;
      });
      s.addEventListener("error", () => {
        // A dropped stream the browser opens again by itself; one answered
        // with an error (the pod restarting behind its proxy) it gives up
        // on, so this tries again, less and less often.
        if (s.readyState === EventSource.CLOSED) retry = setTimeout(connect, Math.min(60_000, 2_000 * 2 ** tries++));
      });
      listen(s);
    };

    const listen = (s: EventSource) => {
      const on = <T>(name: string, fn: (data: T) => void) =>
        s.addEventListener(name, (e) => {
          heard = Date.now();
          try {
            fn(JSON.parse((e as MessageEvent).data) as T);
          } catch {}
        });
      on("ping", () => {
        pings = true;
      });
      on<TwtsNew>("twts.new", (d) => {
        const next = { ...pills };
        for (const v of d.views) next[v] = (next[v] ?? 0) + d.count;
        pills = next;
        notify();
        for (const id of d.feedIds) qc.invalidateQueries({ queryKey: ["feed", id] });
        // A conversation open shows its new replies.
        qc.invalidateQueries({ queryKey: ["thread"] });
      });
      on<TwtChanged>("twt.updated", (d) => {
        if (d.twt) {
          patchTwtEverywhere(qc, d.hash, () => d.twt as Twt);
          // Edited: before the refetch below, which the old hash would miss.
          followEdit(d.hash, d.twt.hash);
        }
        qc.invalidateQueries({ queryKey: ["thread"] }); // opened at any twt of it
      });
      on<TwtChanged>("twt.deleted", (d) => {
        qc.invalidateQueries({ queryKey: ["thread"] }); // opened at any twt of it
        refetchLists(qc);
        dropFromUnread(qc, d.hash);
      });
      on<ReadChange>("read", (d) => {
        for (const h of d.hashes) patchTwtEverywhere(qc, h, (t) => ({ ...t, state: { ...t.state, read: d.read } }));
      });
      on<Counts>("counts", (c) => qc.setQueryData(["counts"], c));
      on<FollowItem>("feed.status", (f) => {
        // A feed fetched or peeked at: what shows it is out of date.
        for (const k of [["feed", f.feed.id], ["card", f.feed.id], ["discover"], ["following"], ["profile"]])
          qc.invalidateQueries({ queryKey: k });
      });
      on<object>("followers", () => {
        qc.invalidateQueries({ queryKey: ["followers"] });
      });
      on<HoldState>("hold", (h) => {
        setHold(h);
        // None left: sent now, or the hold ended (in this tab or another).
        if (h.pending === 0) refreshReleased(qc);
      });
      on<ImportProgress>("import", (p) => {
        setImportProgress(p);
        if (p.stage === "done" || p.stage === "failed") {
          for (const k of ["profile", "list", "following", "followers", "counts", "feed"]) qc.invalidateQueries({ queryKey: [k] });
        }
      });
      on<Mention>("mention", (t) => {
        onMention?.(t);
        toast(`${t.feed.nick} ${t.reply ? "replied" : "mentioned you"}`, { description: t.snippet.slice(0, 120) });
      });
    };

    const check = () => {
      if (document.visibilityState !== "visible") return;
      if (es?.readyState === EventSource.CLOSED) connect();
      else if (pings && Date.now() - heard > silence) connect();
    };
    const visibility = () => {
      if (document.visibilityState === "hidden") {
        hiddenAt = Date.now();
        return;
      }
      const gone = hiddenAt ? Date.now() - hiddenAt : 0;
      hiddenAt = 0;
      check();
      if (gone >= away) void catchUp(qc);
    };
    const online = () => es?.readyState === EventSource.CLOSED && connect();

    connect();
    const watch = setInterval(check, 15_000);
    document.addEventListener("visibilitychange", visibility);
    window.addEventListener("online", online);
    return () => {
      clearTimeout(retry);
      clearInterval(watch);
      document.removeEventListener("visibilitychange", visibility);
      window.removeEventListener("online", online);
      es?.close();
    };
  }, [qc, onMention, enabled, followEdit]);
}
