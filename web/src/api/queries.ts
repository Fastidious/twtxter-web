import { type InfiniteData, infiniteQueryOptions, type QueryClient, queryOptions } from "@tanstack/react-query";
import { dateOrder, timeZone } from "@/lib/time";
import { api } from "./client";
import type {
  Card,
  Conversation,
  Counts,
  Feed,
  FeedRef,
  Followers,
  FollowItem,
  Page,
  ReplyPrefill,
  Search,
  Session,
  Suggestion,
  Thread,
  Twt,
} from "./types.gen";

export type ListView = "timeline" | "unread" | "mentions" | "pod" | "bookmarks";

export const sessionQuery = () =>
  queryOptions({
    queryKey: ["session"],
    queryFn: () => api<Session>("/api/session"),
    staleTime: Number.POSITIVE_INFINITY,
    // Asked even offline, so that the app opens at once and says so,
    // instead of waiting for a network it knows isn't there.
    networkMode: "always",
  });

export const countsQuery = () => queryOptions({ queryKey: ["counts"], queryFn: () => api<Counts>("/api/counts"), staleTime: 60_000 });

const qs = (params: Record<string, string | undefined>) => {
  const p = new URLSearchParams();
  for (const [k, v] of Object.entries(params)) if (v) p.set(k, v);
  const s = p.toString();
  return s ? `?${s}` : "";
};

export const listQuery = (view: ListView) =>
  infiniteQueryOptions({
    queryKey: ["list", view],
    queryFn: ({ pageParam }) => api<Page<Twt>>(`/api/${view}${qs({ before: pageParam })}`),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => last.next,
    // Asked again, Unread would drop the rows read since, under the reader's
    // finger: it starts over when it's opened (useUnreadStartsOver).
    ...(view === "unread" && { staleTime: Number.POSITIVE_INFINITY }),
  });

/**
 * Every list asks the pod again, after a twt of the viewer's own came or
 * went: all but Unread, which has none of them, and keeps its rows.
 */
export function refetchLists(qc: QueryClient) {
  qc.invalidateQueries({ predicate: (q) => q.queryKey[0] === "list" && q.queryKey[1] !== "unread" });
}

/** Takes a twt that's gone out of Unread, the other rows staying where they are. */
export function dropFromUnread(qc: QueryClient, hash: string) {
  qc.setQueryData<InfiniteData<Page<Twt>>>(
    ["list", "unread"],
    (d) => d && { ...d, pages: d.pages.map((p) => ({ ...p, items: p.items.filter((t) => t.hash !== hash) })) },
  );
}

/**
 * A list's place at the pod, by its query key's second part: the views,
 * the timeline's conversations, and the pod's (a reader's Conversations).
 */
export const listPath = (list: string, before?: string) =>
  list === "pod-conversations" ? `/api/pod${qs({ view: "grouped", before })}` : `/api/${list}${qs({ before })}`;

/** The timeline's conversations, or the pod's. */
export const conversationsQuery = (of: "timeline" | "pod" = "timeline") =>
  infiniteQueryOptions({
    queryKey: ["list", of === "pod" ? "pod-conversations" : "conversations"],
    queryFn: ({ pageParam }) => api<Page<Conversation>>(listPath(of === "pod" ? "pod-conversations" : "conversations", pageParam)),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => last.next,
  });

export const feedTwtsQuery = (id: number, archive = false) =>
  infiniteQueryOptions({
    queryKey: ["feed", id, "twts", archive],
    queryFn: ({ pageParam }) => api<Page<Twt>>(`/api/feeds/${id}/twts${qs({ before: pageParam, archive: archive ? "1" : undefined })}`),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => last.next,
  });

export const twtQuery = (hash: string) => queryOptions({ queryKey: ["twt", hash], queryFn: () => api<Twt>(`/api/twts/${hash}`) });

export const threadQuery = (hash: string) =>
  queryOptions({ queryKey: ["thread", hash], queryFn: () => api<Thread>(`/api/threads/${hash}`) });

export const replyPrefillQuery = (hash: string, branch: boolean) =>
  queryOptions({
    queryKey: ["reply", hash, branch],
    queryFn: () => api<ReplyPrefill>(`/api/twts/${hash}/reply${branch ? "?branch=1" : ""}`),
    staleTime: Number.POSITIVE_INFINITY,
  });

export const feedQuery = (id: number) => queryOptions({ queryKey: ["feed", id], queryFn: () => api<Feed>(`/api/feeds/${id}`) });

export const cardQuery = (id: number) =>
  queryOptions({ queryKey: ["card", id], queryFn: () => api<Card>(`/api/feeds/${id}/card`), staleTime: 120_000 });

export const followingQuery = () => queryOptions({ queryKey: ["following"], queryFn: () => api<FollowItem[]>("/api/following") });

/** Who follows the viewer, for them alone. */
export const followersQuery = () => queryOptions({ queryKey: ["followers"], queryFn: () => api<Followers>("/api/followers") });

export const discoverQuery = () => queryOptions({ queryKey: ["discover"], queryFn: () => api<Suggestion[]>("/api/discover") });

/** What a search finds: its dates are days here, read in this browser's order. */
export const searchQuery = (q: string) =>
  infiniteQueryOptions({
    queryKey: ["search", q],
    queryFn: ({ pageParam }) => api<Search>(`/api/search${qs({ q, before: pageParam, tz: timeZone(), order: dateOrder() })}`),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => last.next,
    enabled: !!q.trim(),
  });

export const nicksQuery = (q: string) =>
  queryOptions({ queryKey: ["nicks", q], queryFn: () => api<FeedRef[]>(`/api/nicks${qs({ q })}`), staleTime: 60_000 });

/**
 * After held twts go out, refetches everything that can show one with its
 * "Post now": lists, conversations, feed pages, a twt alone. The pod sends
 * the author no event for each twt ("twts.new" is for everyone else).
 */
export function refreshReleased(qc: QueryClient) {
  refetchLists(qc);
  for (const k of ["thread", "feed", "twt"]) qc.invalidateQueries({ queryKey: [k] });
}

/**
 * Changes a twt wherever it is cached: lists, threads, cards, embeds.
 * Anything shaped like a twt (hash, feed and state) with that hash is
 * passed through fn.
 */
export function patchTwtEverywhere(qc: QueryClient, hash: string, fn: (t: Twt) => Twt) {
  const walk = (v: unknown): unknown => {
    if (Array.isArray(v)) {
      let changed = false;
      const out = v.map((x) => {
        const y = walk(x);
        if (y !== x) changed = true;
        return y;
      });
      return changed ? out : v;
    }
    if (v && typeof v === "object") {
      const o = v as Record<string, unknown>;
      if (o.hash === hash && "state" in o && "feed" in o) return fn(o as unknown as Twt);
      let changed = false;
      const out: Record<string, unknown> = {};
      for (const [k, x] of Object.entries(o)) {
        const y = walk(x);
        if (y !== x) changed = true;
        out[k] = y;
      }
      return changed ? out : v;
    }
    return v;
  };
  for (const q of qc.getQueryCache().getAll()) {
    const key = q.queryKey[0];
    if (key === "session" || key === "counts" || key === "nicks" || key === "reply") continue;
    if (q.state.data !== undefined) qc.setQueryData(q.queryKey, walk(q.state.data));
  }
}
