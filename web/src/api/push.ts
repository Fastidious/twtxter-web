import { workerRegistration } from "@/lib/worker";
import { api } from "./client";
import type { PushKey, PushTest } from "./types.gen";

/**
 * Notifications of mentions and replies, in this browser: its push
 * subscription, made with the pod's key and given to the pod.
 */
export type PushState =
  | "unsupported" // no service worker or Push API here
  | "install" // iPhone or iPad, in Safari: only the Home Screen app can
  | "prototype" // the mock: no pod to push
  | "denied" // the person blocked notifications for the site
  | "off"
  | "on";

const iOS = () => /iPad|iPhone|iPod/.test(navigator.userAgent) || (navigator.platform === "MacIntel" && navigator.maxTouchPoints > 1);
const standalone = () =>
  window.matchMedia("(display-mode: standalone)").matches || (navigator as Navigator & { standalone?: boolean }).standalone === true;

export async function pushState(): Promise<PushState> {
  if (import.meta.env.VITE_MOCK === "1") return "prototype";
  if (!("serviceWorker" in navigator) || !("PushManager" in window) || !("Notification" in window)) {
    return iOS() && !standalone() ? "install" : "unsupported";
  }
  if (Notification.permission === "denied") return "denied";
  const reg = await workerRegistration();
  if (!reg) return "unsupported";
  const sub = await reg.pushManager.getSubscription();
  if (!sub || Notification.permission !== "granted") return "off";
  // Remind the pod of it: it forgets a browser its push service gave up on.
  void api("/api/push/subscriptions", { method: "POST", json: sub.toJSON() }).catch(() => {});
  return "on";
}

function fromBase64URL(s: string): Uint8Array<ArrayBuffer> {
  const bin = atob(s.replace(/-/g, "+").replace(/_/g, "/"));
  const out = new Uint8Array(new ArrayBuffer(bin.length));
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
  return out;
}

const sameKey = (a: ArrayBuffer | null | undefined, b: Uint8Array) =>
  !!a && a.byteLength === b.byteLength && new Uint8Array(a).every((x, i) => x === b[i]);

/** Asks the browser, then subscribes and tells the pod. Must follow a click. */
export async function turnOnPush(): Promise<PushState> {
  const permission = await Notification.requestPermission();
  if (permission !== "granted") return permission === "denied" ? "denied" : "off";
  const reg = await navigator.serviceWorker.ready;
  const { key } = await api<PushKey>("/api/push/key");
  const appKey = fromBase64URL(key);
  // One made with another key (the pod's changed) can't be reused.
  const old = await reg.pushManager.getSubscription();
  if (old && !sameKey(old.options.applicationServerKey, appKey)) await old.unsubscribe();
  const sub = await reg.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: appKey });
  await api("/api/push/subscriptions", { method: "POST", json: sub.toJSON() });
  return "on";
}

export async function turnOffPush(): Promise<PushState> {
  const reg = await workerRegistration();
  const sub = await reg?.pushManager.getSubscription();
  if (sub) {
    await api("/api/push/subscriptions", { method: "DELETE", json: { endpoint: sub.endpoint } }).catch(() => {});
    await sub.unsubscribe();
  }
  return "off";
}

export const sendTestPush = () => api<PushTest>("/api/push/test", { method: "POST" });
