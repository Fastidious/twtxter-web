import { useSyncExternalStore } from "react";
import { cn } from "@/lib/cn";
import { fullTime, shortAgo } from "@/lib/time";

// One ticker for every timestamp on the page.
let now = Date.now();
const subs = new Set<() => void>();
setInterval(() => {
  now = Date.now();
  for (const fn of subs) fn();
}, 15_000);

export function useNow(): number {
  return useSyncExternalStore(
    (fn) => {
      subs.add(fn);
      return () => subs.delete(fn);
    },
    () => now,
  );
}

export function TimeAgo({ ms, raw, className }: { ms: number; raw?: string; className?: string }) {
  useNow();
  return (
    <time
      dateTime={new Date(ms).toISOString()}
      title={raw ? `${fullTime(ms)}\n${raw}` : fullTime(ms)}
      className={cn("shrink-0 font-mono text-meta text-faint tabular-nums", className)}
    >
      {shortAgo(ms)}
    </time>
  );
}
