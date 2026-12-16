import { useQuery } from "@tanstack/react-query";
import { useEffect } from "react";
import { countsQuery, sessionQuery } from "@/api/queries";
import { workerRegistration } from "./worker";

/**
 * The count on the app's icon: unread mentions, where the system shows a
 * number (the Home Screen app on iPhone and iPad, installed apps on
 * computers). While the app is closed, pushes keep it (sw/sw.ts).
 *
 * Caught up, the app's notifications go too: they're read. On Android
 * they're what puts a dot on the icon, so that goes with them.
 */
export function useAppBadge() {
  const session = useQuery(sessionQuery()).data;
  const signedIn = !!session?.user;
  const counts = useQuery({ ...countsQuery(), enabled: signedIn }).data;
  // Signed out, nothing waits; signed in, what Mentions counts, once known.
  const n = !session ? undefined : signedIn ? counts?.mentions : 0;
  useEffect(() => {
    if (n !== undefined) void showOnIcon(n);
  }, [n]);
}

async function showOnIcon(n: number) {
  try {
    if (n > 0) {
      if ("setAppBadge" in navigator) await navigator.setAppBadge(n);
      return;
    }
    if ("clearAppBadge" in navigator) await navigator.clearAppBadge();
  } catch {
    // Not allowed here: no notifications, or not installed.
    if (n > 0) return;
  }
  try {
    const reg = await workerRegistration();
    for (const note of (await reg?.getNotifications()) ?? []) note.close();
  } catch {
    // No worker to ask.
  }
}
