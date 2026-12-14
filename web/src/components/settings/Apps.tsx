import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { SquareTerminal } from "lucide-react";
import { toast } from "sonner";
import { appsQuery, disconnectApp } from "@/api/apps";
import { shortAgo } from "@/lib/time";
import { Button } from "../ui/primitives";
import { Field } from "./Field";

/** Apps that use the account, such as twtxter in a terminal. */
export function Apps() {
  const qc = useQueryClient();
  const q = useQuery(appsQuery());
  const items = q.data ?? [];
  const remove = useMutation({
    mutationFn: disconnectApp,
    onSuccess: () => {
      toast("App disconnected");
      void qc.invalidateQueries({ queryKey: ["apps"] });
    },
    onError: () => toast.error("Couldn't disconnect the app. Try again."),
  });
  return (
    <>
      <Field
        label="Connected apps"
        hint={
          items.length
            ? "They read and post as you, until you disconnect them."
            : q.data && "None yet. To use this account in a terminal, choose “Connect to a pod” in twtxter."
        }
      >
        {null}
      </Field>
      {items.length > 0 && (
        <ul aria-label="Connected apps" className="-mt-1 divide-y divide-line rounded-[10px] border border-line">
          {items.map((a) => (
            <li key={a.id} className="flex min-h-12 items-center gap-3 px-3.5 py-2 text-small">
              <SquareTerminal className="size-4 shrink-0 text-muted" strokeWidth={1.75} aria-hidden />
              <span className="flex min-w-0 flex-1 flex-col">
                <span className="truncate text-fg">{a.name}</span>
                <span className="truncate font-mono text-meta text-faint">
                  {a.usedAt ? `used ${shortAgo(a.usedAt)}` : `connected ${shortAgo(a.createdAt)}`}
                  {a.ip && ` · ${a.ip}`}
                </span>
              </span>
              <Button
                size="sm"
                variant="quiet"
                className="-mr-1.5"
                aria-label={`Disconnect ${a.name}`}
                onClick={() => remove.mutate(a.id)}
                disabled={remove.isPending && remove.variables === a.id}
              >
                Disconnect
              </Button>
            </li>
          ))}
        </ul>
      )}
    </>
  );
}
