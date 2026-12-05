import { queryOptions } from "@tanstack/react-query";
import { useSyncExternalStore } from "react";
import { api } from "./client";
import type { Domain, DomainRequest, ImportProgress, ImportRequest, Profile } from "./types.gen";

/** The viewer's own feed: what it says about them, its domains, import. */

export const profileQuery = () => queryOptions({ queryKey: ["profile"], queryFn: () => api<Profile>("/api/me/profile") });
export const putProfile = (p: Profile) => api<Profile>("/api/me/profile", { method: "PUT", json: p });
export function putAvatar(file: File) {
  const form = new FormData();
  form.append("file", file);
  return api<Profile>("/api/me/avatar", { method: "PUT", body: form });
}
export const deleteAvatar = () => api<Profile>("/api/me/avatar", { method: "DELETE" });

export const domainsQuery = () =>
  queryOptions({ queryKey: ["domains"], queryFn: () => api<{ items: Domain[] }>("/api/me/domains").then((d) => d.items) });
export const addDomain = (req: DomainRequest) => api<Domain>("/api/me/domains", { method: "POST", json: req });
export const verifyDomain = (host: string) => api<Domain>(`/api/me/domains/${encodeURIComponent(host)}/verify`, { method: "POST" });
export const deleteDomain = (host: string) => api<void>(`/api/me/domains/${encodeURIComponent(host)}`, { method: "DELETE" });
/** Starts using one of the pod's domains; deleteDomain stops. */
export const startUsingDomain = (host: string) =>
  api<{ items: Domain[] }>(`/api/me/domains/${encodeURIComponent(host)}/use`, { method: "POST" }).then((d) => d.items);
/** Makes a verified domain, or a pod domain in use, the feed's main address; or (main false) the pod's address again. */
export const setMainDomain = (host: string, main: boolean) =>
  api<{ items: Domain[] }>(`/api/me/domains/${encodeURIComponent(host)}/main`, { method: main ? "POST" : "DELETE" }).then((d) => d.items);

export const startImport = (req: ImportRequest) => api<ImportProgress>("/api/me/import", { method: "POST", json: req });

// The running import, as import events report it.
let progress: ImportProgress | null = null;
const listeners = new Set<() => void>();

export function setImportProgress(p: ImportProgress | null) {
  progress = p;
  for (const fn of listeners) fn();
}

export function useImportProgress() {
  return useSyncExternalStore(
    (fn) => {
      listeners.add(fn);
      return () => listeners.delete(fn);
    },
    () => progress,
  );
}
