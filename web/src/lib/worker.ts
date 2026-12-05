/**
 * The service worker (sw/sw.ts), on a pod: it keeps the app for when the
 * network is gone and shows pushed notifications. A notification's click
 * comes back here, to open its twt through the router.
 */
export function startWorker(open: (path: string) => void) {
  if (!("serviceWorker" in navigator)) return;
  navigator.serviceWorker.register("/sw.js").catch((e) => console.warn("service worker:", e));
  navigator.serviceWorker.addEventListener("message", (e: MessageEvent<{ type?: string; path?: unknown }>) => {
    if (e.data?.type === "open" && typeof e.data.path === "string" && e.data.path.startsWith("/")) open(e.data.path);
  });
}

/** The worker's registration, once it's ready; none without one. */
export async function workerRegistration(): Promise<ServiceWorkerRegistration | undefined> {
  if (!("serviceWorker" in navigator) || import.meta.env.VITE_MOCK === "1") return undefined;
  return navigator.serviceWorker.getRegistration("/");
}
