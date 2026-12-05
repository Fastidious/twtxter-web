import { infiniteQueryOptions, queryOptions } from "@tanstack/react-query";
import { api } from "./client";
import type { Feed, Page, Twt } from "./types.gen";

/** The pod's public pages: the people here and their twts, for anyone. */

export const publicUserQuery = (nick: string) =>
  queryOptions({
    queryKey: ["public", "user", nick],
    queryFn: () => api<Feed>(`/api/public/users/${encodeURIComponent(nick)}`),
    retry: false,
  });

export const publicTwtsQuery = (nick: string) =>
  infiniteQueryOptions({
    queryKey: ["public", "twts", nick],
    queryFn: ({ pageParam }) =>
      api<Page<Twt>>(`/api/public/users/${encodeURIComponent(nick)}/twts${pageParam ? `?before=${encodeURIComponent(pageParam)}` : ""}`),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => last.next,
  });

export const publicTwtQuery = (hash: string) =>
  queryOptions({
    queryKey: ["public", "twt", hash],
    queryFn: () => api<Twt>(`/api/public/twts/${encodeURIComponent(hash)}`),
    retry: false,
  });

/** A public page's path: /~nick, or /~nick/<hash>. */
export const publicPage = (path: string) => /^\/~[a-z0-9_]+(\/[a-z2-7]{7,12})?\/?$/.test(path);
