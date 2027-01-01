import { api } from "./client";
import type {
  AdminDomain,
  AdminHook,
  AdminStats,
  AdminUser,
  AdminUserChange,
  ArchiveSettings,
  CertReview,
  FailingFeed,
  Feed,
  Invite,
  Pod,
  ResetInfo,
  ResetLink,
  Session,
} from "./types.gen";

/** The pod's admin pages, and the reset link's page. */

export const adminStatsQuery = () => ({ queryKey: ["admin", "stats"], queryFn: () => api<AdminStats>("/api/admin/stats") });
export const adminUsersQuery = () => ({ queryKey: ["admin", "users"], queryFn: () => api<AdminUser[]>("/api/admin/users") });
export const adminInvitesQuery = () => ({ queryKey: ["admin", "invites"], queryFn: () => api<Invite[]>("/api/admin/invites") });
export const adminCertsQuery = () => ({ queryKey: ["admin", "certs"], queryFn: () => api<CertReview[]>("/api/admin/certs") });
export const failingFeedsQuery = () => ({ queryKey: ["admin", "feeds"], queryFn: () => api<FailingFeed[]>("/api/admin/feeds") });
export const adminDomainsQuery = () => ({ queryKey: ["admin", "domains"], queryFn: () => api<AdminDomain[]>("/api/admin/domains") });
export const adminArchivesQuery = () => ({ queryKey: ["admin", "archives"], queryFn: () => api<ArchiveSettings>("/api/admin/archives") });
export const adminHookQuery = () => ({ queryKey: ["admin", "hook"], queryFn: () => api<AdminHook>("/api/admin/hook") });

export const changeUser = (id: number, change: AdminUserChange) =>
  api<AdminUser>(`/api/admin/users/${id}`, { method: "PATCH", json: change });
export const deleteUser = (id: number) => api<void>(`/api/admin/users/${id}`, { method: "DELETE" });
export const makeResetLink = (id: number) => api<ResetLink>(`/api/admin/users/${id}/reset`, { method: "POST" });
export const withdrawAnyInvite = (id: number) => api<void>(`/api/admin/invites/${id}`, { method: "DELETE" });
export const verifyDomain = (host: string) => api<AdminDomain>(`/api/admin/domains/${encodeURIComponent(host)}/verify`, { method: "POST" });
export const removeDomain = (host: string) => api<void>(`/api/admin/domains/${encodeURIComponent(host)}`, { method: "DELETE" });
export const addPodDomain = (host: string) => api<AdminDomain>("/api/admin/domains", { method: "POST", json: { host } });
export const setOpenReading = (open: boolean) => api<Pod>("/api/admin/reading", { method: "PUT", json: { open } });
export const setPodDescription = (description: string) => api<Pod>("/api/admin/description", { method: "PUT", json: { description } });
export const setWordmark = (wordmark: string) => api<Pod>("/api/admin/wordmark", { method: "PUT", json: { wordmark } });
export const setArchives = (a: ArchiveSettings) => api<ArchiveSettings>("/api/admin/archives", { method: "PUT", json: a });
export const fetchFeedNow = (id: number) => api<Feed>(`/api/admin/feeds/${id}/fetch`, { method: "POST" });

export const resetInfo = (token: string) => api<ResetInfo>("/api/reset/check", { method: "POST", json: { token } });
export const resetPassword = (token: string, password: string) => api<Session>("/api/reset", { method: "POST", json: { token, password } });
