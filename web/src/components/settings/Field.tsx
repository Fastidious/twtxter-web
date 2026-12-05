import type { ReactNode } from "react";

export function Section({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="border-b border-line py-7 last:border-0">
      <h2 className="mb-4 text-title font-semibold text-fg">{title}</h2>
      <div className="flex flex-col gap-5">{children}</div>
    </section>
  );
}

export function Field({ label, hint, children }: { label: string; hint?: string; children: ReactNode }) {
  return (
    <div className="flex flex-wrap items-center justify-between gap-x-6 gap-y-2">
      <div className="min-w-[200px] flex-1">
        <div className="font-medium text-fg">{label}</div>
        {hint && <p className="mt-0.5 text-small text-muted">{hint}</p>}
      </div>
      {children}
    </div>
  );
}
