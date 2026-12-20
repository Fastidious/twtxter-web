import { useMutation, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { useFollowEdit } from "@/lib/ui";
import { fetchFeedNow } from "./admin";
import { ApiError, api } from "./client";
import { patchTwtEverywhere, refreshReleased } from "./queries";
import type { Counts, EditRequest, FeedRef, FollowRequest, PostRequest, ReadRequest, RenameRequest, Twt } from "./types.gen";

const failed = (what: string) => (err: unknown) => {
  toast.error(err instanceof ApiError ? err.message : `Couldn't ${what}. Check your connection and try again.`);
};

/** Read and bookmark toggles, optimistic. */
export function useTwtState() {
  const qc = useQueryClient();
  const read = useMutation({
    mutationFn: ({ hash, read }: { hash: string; read: boolean }) => api(`/api/twts/${hash}/read`, { method: read ? "PUT" : "DELETE" }),
    onMutate: ({ hash, read }) => {
      patchTwtEverywhere(qc, hash, (t) => ({ ...t, state: { ...t.state, read } }));
    },
    onSettled: () => qc.invalidateQueries({ queryKey: ["counts"] }),
  });
  const bookmark = useMutation({
    mutationFn: ({ hash, on }: { hash: string; on: boolean }) => api(`/api/twts/${hash}/bookmark`, { method: on ? "PUT" : "DELETE" }),
    onMutate: ({ hash, on }) => {
      patchTwtEverywhere(qc, hash, (t) => ({ ...t, state: { ...t.state, bookmarked: on } }));
    },
    onSuccess: (_d, { on }) => {
      toast(on ? "Bookmarked" : "Bookmark removed");
      qc.invalidateQueries({ queryKey: ["list", "bookmarks"] });
    },
    onError: failed("change the bookmark"),
  });
  return {
    markRead: (t: Twt, value = true) => {
      if (t.state.read !== value) read.mutate({ hash: t.hash, read: value });
    },
    toggleBookmark: (t: Twt) => bookmark.mutate({ hash: t.hash, on: !t.state.bookmarked }),
  };
}

const showsTwts = new Set(["list", "feed", "thread", "search"]);

/** Marks a view, a feed, a conversation or some twts read. */
export function useMarkAllRead() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (what: ReadRequest) => api<{ marked: number }>("/api/read", { method: "POST", json: what }),
    onSuccess: ({ marked }) => {
      qc.invalidateQueries({ type: "active", predicate: (q) => showsTwts.has(String(q.queryKey[0])) });
      // These count unread twts, and the pod's "read" event only says
      // which twts were read.
      for (const k of [["list", "conversations"], ["following"], ["counts"]]) qc.invalidateQueries({ queryKey: k });
      toast(marked ? `Marked ${marked} as read` : "Nothing unread here");
    },
    onError: failed("mark them read"),
  });
}

export function usePost() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (req: PostRequest) => api<Twt>("/api/twts", { method: "POST", json: req }),
    onSuccess: (t) => {
      qc.invalidateQueries({ queryKey: ["list"] });
      qc.invalidateQueries({ queryKey: ["thread"] }); // opened at any twt of it
      qc.invalidateQueries({ queryKey: ["feed", t.feed.id] });
    },
    onError: failed("post the twt"),
  });
}

export function useEditTwt() {
  const qc = useQueryClient();
  const followEdit = useFollowEdit();
  return useMutation({
    mutationFn: ({ hash, ...req }: EditRequest & { hash: string }) => api<Twt>(`/api/twts/${hash}`, { method: "PATCH", json: req }),
    // The edited twt has a new hash: it takes the old one's place.
    onSuccess: (t, { hash }) => {
      patchTwtEverywhere(qc, hash, () => t);
      followEdit(hash, t.hash);
    },
    onError: failed("save the edit"),
  });
}

export function useDeleteTwt() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (t: Twt) => api(`/api/twts/${t.hash}`, { method: "DELETE" }),
    onSuccess: (_d, t) => {
      toast(t.state.held ? "Deleted before anyone saw it" : "Deleted from your feed");
      qc.invalidateQueries({ queryKey: ["list"] });
      qc.invalidateQueries({ queryKey: ["thread"] });
    },
    onError: failed("delete the twt"),
  });
}

export function useReleaseHolds() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: () => api<{ released: number }>("/api/holds/release", { method: "POST" }),
    onSuccess: ({ released }) => {
      if (released) toast(released === 1 ? "Published" : `Published ${released} twts`);
      refreshReleased(qc);
    },
  });
}

/**
 * inline: the form shows the pod's refusal by its field, so only a failure
 * to reach the pod gets a toast.
 */
export function useFollow({ inline = false } = {}) {
  const qc = useQueryClient();
  const follow = useMutation({
    mutationFn: (req: FollowRequest) => api<FeedRef>("/api/follows", { method: "POST", json: req }),
    onSuccess: (f) => {
      toast(`Following ${f.nick}`);
      qc.invalidateQueries();
    },
    onError: (err) => (inline && err instanceof ApiError ? undefined : failed("follow that feed")(err)),
  });
  const unfollow = useMutation({
    mutationFn: (f: FeedRef) => api(`/api/follows/${f.id}`, { method: "DELETE" }),
    onSuccess: (_d, f) => {
      toast(`Unfollowed ${f.nick}`, {
        action: { label: "Undo", onClick: () => follow.mutate({ url: f.url, nick: f.nick }) },
      });
      qc.invalidateQueries();
    },
    onError: failed("unfollow that feed"),
  });
  return { follow, unfollow };
}

export function useMute() {
  const qc = useQueryClient();
  const m = useMutation({
    mutationFn: ({ feed, on }: { feed: FeedRef; on: boolean }) => api(`/api/mutes/${feed.id}`, { method: on ? "PUT" : "DELETE" }),
    onSuccess: (_d, { feed, on }) => {
      if (on) {
        toast(`Muted ${feed.nick}. Their twts are hidden everywhere.`, {
          action: { label: "Undo", onClick: () => m.mutate({ feed, on: false }) },
        });
      } else {
        toast(`Unmuted ${feed.nick}`);
      }
      qc.invalidateQueries();
    },
    onError: failed("change that"),
  });
  return m;
}

/**
 * Gives a feed you follow a name of your own; "" goes back to its nick. The
 * form shows the pod's refusal by its field, so only a failure to reach the
 * pod gets a toast.
 */
export function useRename() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ feed, nick }: { feed: FeedRef; nick: string }) =>
      api<FeedRef>(`/api/follows/${feed.id}`, { method: "PATCH", json: { nick } satisfies RenameRequest }),
    onSuccess: (f, { feed }) => {
      if (f.nick !== feed.nick) toast(`Renamed ${feed.nick} to ${f.nick}`);
      qc.invalidateQueries();
    },
    onError: (err) => (err instanceof ApiError ? undefined : failed("rename that feed")(err)),
  });
}

/** An admin fetches a failing feed now, instead of waiting out its backoff. */
export function useCheckNow() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: fetchFeedNow,
    onSuccess: (f) => {
      qc.setQueryData(["feed", f.id], f);
      qc.invalidateQueries();
      if (f.status === "ok") toast(`${f.nick}'s feed works again`);
      else toast(`${f.nick}'s feed ${f.status === "gone" ? "is still gone" : "still fails"}`, { description: f.error });
    },
    onError: failed("check the feed"),
  });
}

export function setCounts(qc: ReturnType<typeof useQueryClient>, c: Counts) {
  qc.setQueryData(["counts"], c);
}
