import { type QueryClient, queryOptions } from "@tanstack/react-query";
import { ApiError, api } from "./client";
import type { Invite, InviteInfo, Invites, JoinRequest, LoginRequest, PasswordRequest, Session, SetupRequest } from "./types.gen";

export const invitesQuery = () => queryOptions({ queryKey: ["invites"], queryFn: () => api<Invites>("/api/me/invites") });

export const inviteInfoQuery = (code: string) =>
  queryOptions({
    queryKey: ["invite", code],
    queryFn: () => api<InviteInfo>(`/api/invites/${encodeURIComponent(code)}`),
    staleTime: Number.POSITIVE_INFINITY,
  });

export const login = (req: LoginRequest) => api<Session>("/api/login", { method: "POST", json: req });
export const setup = (req: SetupRequest) => api<Session>("/api/setup", { method: "POST", json: req });
export const join = (req: JoinRequest) => api<Session>("/api/join", { method: "POST", json: req });
export const createInvite = () => api<Invite>("/api/me/invites", { method: "POST" });
export const revokeInvite = (id: number) => api<void>(`/api/me/invites/${id}`, { method: "DELETE" });
export const changePassword = (req: PasswordRequest) => api<void>("/api/me/password", { method: "PUT", json: req });

/**
 * Someone else is here now, or nobody: forget everything cached for whoever
 * was, and start from this session. The session's own query stays, with new
 * data: the look and the shell watch it from above the routes, never
 * re-render on a navigation, and would go on watching a removed one (the
 * signed-in theme showed only after a reload).
 */
export function startOver(qc: QueryClient, s: Session) {
  qc.removeQueries({ predicate: (q) => q.queryKey[0] !== "session" });
  qc.getMutationCache().clear();
  qc.setQueryData(["session"], s);
}

/** Signed out, by choice or because the session ended. */
export function signedOut(qc: QueryClient) {
  const pod = qc.getQueryData<Session>(["session"])?.pod;
  if (pod) startOver(qc, { pod, setupNeeded: false });
  else qc.clear();
}

export async function logout(qc: QueryClient) {
  await api<void>("/api/logout", { method: "POST" });
  signedOut(qc);
}

/** Pages for people who aren't signed in. */
export const signedOutPage = (path: string) => /^\/(login|setup|join|reset)(\/|$)/.test(path);

/** Where to go after signing in: a path on this pod, never another site. */
export function safeNext(next: string | undefined): string {
  return next?.startsWith("/") && !next.startsWith("//") && !next.startsWith("/\\") ? next : "/";
}

/** What went wrong with a form, as the pod said it. */
export function formErrors(e: unknown): { message?: string; fields: Record<string, string> } {
  if (!(e instanceof ApiError))
    return { message: e ? "Couldn't reach the pod. Check your connection and try again." : undefined, fields: {} };
  const fields = e.problem.fields ?? {};
  const message = Object.keys(fields).length ? undefined : e.problem.detail || e.problem.title;
  return { message, fields };
}
