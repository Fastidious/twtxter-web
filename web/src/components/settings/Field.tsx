import type { ReactNode } from "react";
import { cn } from "@/lib/cn";

/** The line above a setting that isn't the first in its panel. */
export const ruled = "sm:not-first:border-t sm:not-first:border-line sm:not-first:pt-5";

/**
 * A group of settings: its title, and a round panel with a line above each
 * setting but the first. Phones have no room for the panel's sides, so
 * there a line ends the group instead.
 */
export function Section({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="py-6 max-sm:border-b max-sm:border-line max-sm:last:border-0 sm:pb-3">
      <h2 className="mb-4 text-title font-semibold text-fg sm:mb-3 sm:px-1">{title}</h2>
      <div className="flex flex-col gap-5 sm:rounded-pop sm:border sm:border-line sm:bg-canvas/40 sm:p-5">{children}</div>
    </section>
  );
}

export function Field({ label, hint, children }: { label: string; hint?: string; children: ReactNode }) {
  return (
    <div className={cn("flex flex-wrap items-center justify-between gap-x-6 gap-y-2", ruled)}>
      <div className="min-w-[200px] flex-1">
        <div className="font-medium text-fg">{label}</div>
        {hint && <p className="mt-0.5 text-small text-muted">{hint}</p>}
      </div>
      {children}
    </div>
  );
}
