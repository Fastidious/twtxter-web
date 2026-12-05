import { useEffect } from "react";

/**
 * This tab of the app, and whether it's in view, for the pod: it pushes
 * notifications only while no tab of yours is. A tab in view says so
 * every 40 seconds; the pod forgets one that stops.
 */

function tabId(): string {
  // crypto.randomUUID needs a secure context, which a pod on a LAN address
  // isn't.
  const b = crypto.getRandomValues(new Uint8Array(12));
  return Array.from(b, (x) => x.toString(16).padStart(2, "0")).join("");
}

export const TAB = tabId();

export function reportPresence(visible = document.visibilityState === "visible", leaving = false) {
  const body = JSON.stringify({ tab: TAB, visible });
  if (leaving && navigator.sendBeacon) {
    navigator.sendBeacon("/api/presence", new Blob([body], { type: "application/json" }));
    return;
  }
  void fetch("/api/presence", { method: "POST", headers: { "Content-Type": "application/json" }, body, keepalive: true }).catch(() => {});
}

export function usePresence(enabled: boolean) {
  useEffect(() => {
    if (!enabled) return;
    const update = () => reportPresence();
    const leave = () => reportPresence(false, true);
    update();
    const beat = setInterval(() => document.visibilityState === "visible" && reportPresence(true), 40_000);
    document.addEventListener("visibilitychange", update);
    window.addEventListener("pagehide", leave);
    return () => {
      clearInterval(beat);
      document.removeEventListener("visibilitychange", update);
      window.removeEventListener("pagehide", leave);
    };
  }, [enabled]);
}
