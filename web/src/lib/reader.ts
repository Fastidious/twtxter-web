import { useQuery } from "@tanstack/react-query";
import { useRouterState } from "@tanstack/react-router";
import { publicPage } from "@/api/public";
import { sessionQuery } from "@/api/queries";
import type { Session } from "@/api/types.gen";

/**
 * A reader: signed out, on a pod open to readers (the admin page's
 * switch). The app is theirs to read, in the same frame, without its
 * actions: the pod's timeline, the conversations its people take part
 * in, and the pages of the people here.
 */
export const isReader = (s: Session | undefined) => !!s && !s.user && !!s.pod.openReading;

export function useReader() {
  return isReader(useQuery(sessionQuery()).data);
}

/** The pages a reader may open; every other leads to signing in. */
export const readerPage = (path: string) =>
  path === "/" || path === "/conversations" || /^\/t\/[a-z2-7]{7,12}\/?$/.test(path) || publicPage(path);

/** Where Sign in leads a reader: back here, signed in, after. */
export function useSignInNext() {
  const href = useRouterState({ select: (s) => s.location.href });
  const path = useRouterState({ select: (s) => s.location.pathname });
  return path === "/" ? undefined : href;
}
