import { RefreshCw } from "lucide-react";
import { useCheckNow } from "@/api/actions";
import { cn } from "@/lib/cn";
import { IconButton } from "../ui/primitives";

/**
 * An admin's "Check now" for a failing feed: fetches it at once instead
 * of waiting out its backoff, which grows to a day.
 */
export function CheckNow({ id, nick, className }: { id: number; nick?: string; className?: string }) {
  const check = useCheckNow();
  const busy = check.isPending;
  return (
    <IconButton
      label={busy ? "Checking…" : nick ? `Check ${nick} now` : "Check now"}
      onClick={() => check.mutate(id)}
      disabled={busy}
      aria-busy={busy}
      className={cn("-my-1.5", className)}
    >
      <RefreshCw className={cn("size-4", busy && "animate-spin text-accent")} strokeWidth={1.75} />
    </IconButton>
  );
}
