// twtxter's service worker: the app's shell and files for when the network
// is gone, so the installed app opens; and notifications pushed by the pod.
// The build stamps VERSION and ASSETS (vite.config.ts, serviceWorker).

declare const VERSION: string;
declare const ASSETS: string[];

// A classic script, not a module: every browser registers those.
const sw = self as unknown as ServiceWorkerGlobalScope;
const CACHE = `twtxter-${VERSION}`;
const SHELL = "/";

// What the pod answers itself, never the app: the API, images, feeds.
const POD = /^\/(api|media|img|av|whoFollows|_caddy)(\/|$)|^\/~[^/]+\/.+\.(txt|jpg|png)$|^\/~[^/]+\/avatar$/;

sw.addEventListener("install", (e) => {
  e.waitUntil(
    (async () => {
      const cache = await caches.open(CACHE);
      await cache.addAll([SHELL, ...ASSETS]);
      await sw.skipWaiting();
    })(),
  );
});

sw.addEventListener("activate", (e) => {
  e.waitUntil(
    (async () => {
      for (const name of await caches.keys()) if (name !== CACHE) await caches.delete(name);
      await sw.clients.claim();
    })(),
  );
});

sw.addEventListener("fetch", (e) => {
  const req = e.request;
  const url = new URL(req.url);
  if (req.method !== "GET" || url.origin !== sw.location.origin || POD.test(url.pathname)) return;
  if (req.mode === "navigate") {
    // The network first: each page carries its own nonce and, for public
    // pages, its own head. Offline, the shell.
    e.respondWith(fetch(req).catch(async () => (await caches.match(SHELL)) ?? Response.error()));
    return;
  }
  if (url.pathname.startsWith("/assets/")) {
    // Named by their content: what's cached is what the network would say.
    e.respondWith(
      (async () => {
        const hit = await caches.match(req);
        if (hit) return hit;
        const res = await fetch(req);
        if (res.ok) {
          const copy = res.clone();
          e.waitUntil(caches.open(CACHE).then((c) => c.put(req, copy)));
        }
        return res;
      })(),
    );
  }
});

// What the pod pushes: a mention or a reply, while no tab of the app is in
// view (the pod knows; this checks again, for a tab that just came back),
// and how many mentions wait unread, for the app's icon.
type Push = { title?: string; body?: string; url?: string; tag?: string; icon?: string; always?: boolean; unread?: number };

sw.addEventListener("push", (e) => {
  let p: Push = {};
  try {
    p = e.data?.json() ?? {};
  } catch {
    p = { body: e.data?.text() };
  }
  e.waitUntil(
    (async () => {
      if (typeof p.unread === "number") await badge(p.unread);
      const wins = await sw.clients.matchAll({ type: "window", includeUncontrolled: true });
      if (!p.always && wins.some((w) => w.focused && w.visibilityState === "visible")) return;
      await sw.registration.showNotification(p.title ?? "twtxter", {
        body: p.body ?? "",
        icon: p.icon ?? "/icons/icon-192.png",
        badge: "/icons/badge-96.png",
        tag: p.tag,
        data: { url: p.url ?? "/" },
      });
    })(),
  );
});

// The count on the app's icon, where the system shows one (the Home Screen
// app on iPhone and iPad, installed apps on computers). Android shows a dot
// for notifications instead; some browsers have neither.
async function badge(n: number) {
  const nav = sw.navigator;
  try {
    if (n > 0 && "setAppBadge" in nav) await nav.setAppBadge(n);
    else if (n <= 0 && "clearAppBadge" in nav) await nav.clearAppBadge();
  } catch {
    // Not allowed here: no notifications, or not installed.
  }
}

// A notification opens its twt: in a window of the app if there is one,
// through its router (no reload), else in a new one.
sw.addEventListener("notificationclick", (e) => {
  e.notification.close();
  const url = new URL((e.notification.data as { url?: string } | null)?.url ?? "/", sw.location.origin);
  const path = url.origin === sw.location.origin ? url.pathname + url.search : "/";
  e.waitUntil(
    (async () => {
      const wins = await sw.clients.matchAll({ type: "window", includeUncontrolled: true });
      const win = wins.find((w) => w.visibilityState === "visible") ?? wins[0];
      if (win) {
        await win.focus();
        win.postMessage({ type: "open", path });
        return;
      }
      await sw.clients.openWindow(path);
    })(),
  );
});

// The browser replaced the subscription: tell the pod the new one.
sw.addEventListener("pushsubscriptionchange", (e) => {
  const ev = e as ExtendableEvent & { oldSubscription?: PushSubscription | null };
  ev.waitUntil(
    (async () => {
      const key = await fetch("/api/push/key").then((r) => (r.ok ? r.text() : ""));
      if (!key) return;
      const sub = await sw.registration.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: fromBase64URL(key) });
      await fetch("/api/push/subscriptions", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ ...sub.toJSON(), replaces: ev.oldSubscription?.endpoint }),
      });
    })(),
  );
});

function fromBase64URL(s: string): Uint8Array<ArrayBuffer> {
  const bin = atob(s.replace(/-/g, "+").replace(/_/g, "/"));
  const out = new Uint8Array(new ArrayBuffer(bin.length));
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
  return out;
}
