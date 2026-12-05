import { queryOptions, useMutation, useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { toast } from "sonner";
import { formErrors } from "./account";
import { ApiError, api } from "./client";
import type { CertDecision, Feed, Filter, FilterRequest, LookupRequest, Mutes } from "./types.gen";

/** Reading depth: filters, mutes, opening a feed by its address, certificate review. */

export const filtersQuery = () =>
  queryOptions({ queryKey: ["filters"], queryFn: () => api<{ items: Filter[] }>("/api/me/filters").then((d) => d.items) });
export const addFilter = (req: FilterRequest) => api<Filter>("/api/me/filters", { method: "POST", json: req });
export const deleteFilter = (id: number) => api<void>(`/api/me/filters/${id}`, { method: "DELETE" });

export const mutesQuery = () => queryOptions({ queryKey: ["mutes"], queryFn: () => api<Mutes>("/api/mutes") });

/** Mutes or unmutes a conversation, by any twt in it. */
export function useMuteThread() {
  const qc = useQueryClient();
  const m = useMutation({
    mutationFn: ({ hash, on }: { hash: string; on: boolean }) => api(`/api/threads/${hash}/mute`, { method: on ? "PUT" : "DELETE" }),
    onSuccess: (_d, { hash, on }) => {
      qc.invalidateQueries();
      if (on) {
        toast("Conversation muted. It stays out of your lists.", {
          action: { label: "Undo", onClick: () => m.mutate({ hash, on: false }) },
        });
      } else {
        toast("Conversation unmuted");
      }
    },
    onError: () => toast.error("Couldn't change that. Try again."),
  });
  return m;
}

/** Opens a feed by its address: the pod looks at it first if it has to. */
/** inline: as useFollow's. */
export function useOpenFeedURL({ inline = false } = {}) {
  const navigate = useNavigate();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (req: LookupRequest) => api<Feed>("/api/feeds/lookup", { method: "POST", json: req }),
    onSuccess: (f) => {
      qc.setQueryData(["feed", f.id], f);
      navigate({ to: "/f/$feedId", params: { feedId: String(f.id) } });
    },
    onError: (e) => {
      if (!(inline && e instanceof ApiError)) toast.error(formErrors(e).fields.url ?? formErrors(e).message ?? "Couldn't open that feed.");
    },
  });
}

export const decideCert = (server: string, trust: boolean, req?: CertDecision) =>
  api<void>(`/api/admin/certs/${encodeURIComponent(server)}/${trust ? "trust" : "keep"}`, {
    method: "POST",
    json: trust ? req : undefined,
  });
