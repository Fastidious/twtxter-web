import { api } from "./client";
import type { App, ConnectDecision, ConnectPending } from "./types.gen";

/** Apps connected to the account, such as twtxter in a terminal. */
export const appsQuery = () => ({ queryKey: ["apps"], queryFn: () => api<App[]>("/api/apps") });

export const disconnectApp = (id: number) => api<void>(`/api/apps/${id}`, { method: "DELETE" });

/** The app waiting to be connected, by the code it shows. */
export const pendingAppQuery = (code: string) => ({
  queryKey: ["connect", code],
  queryFn: () => api<ConnectPending>(`/api/connect/${encodeURIComponent(code)}`),
  retry: false,
  // Asked once: after deciding, the code is unknown to the pod.
  staleTime: Number.POSITIVE_INFINITY,
  refetchOnWindowFocus: false,
});

export const decideApp = ({ code, approve }: { code: string } & ConnectDecision) =>
  api<void>(`/api/connect/${encodeURIComponent(code)}`, { method: "POST", json: { approve } });
