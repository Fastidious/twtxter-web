import { Link, useRouterState } from "@tanstack/react-router";
import { ArrowLeft, CheckCheck } from "lucide-react";
import type { ReactNode } from "react";
import { useMarkAllRead } from "@/api/actions";
import type { ReadRequest } from "@/api/types.gen";
import { cn } from "@/lib/cn";
import { useKeys } from "@/lib/keys";
import { useReader } from "@/lib/reader";
import { useGoBack } from "@/lib/ui";
import { IconButton } from "../ui/primitives";

/** The sticky title bar of the feed column. */
export function PageHeader({ title, sub, back, children }: { title: ReactNode; sub?: ReactNode; back?: boolean; children?: ReactNode }) {
  const goBack = useGoBack();
  return (
    <header className="sticky top-0 z-20 flex h-14 items-center gap-3 border-b border-line bg-[color-mix(in_oklab,var(--tx-canvas)_86%,transparent)] px-(--gutter) backdrop-blur-md">
      {back && (
        <IconButton label="Back" keys="esc" onClick={goBack} className="-ml-2">
          <ArrowLeft className="size-[18px]" strokeWidth={1.75} />
        </IconButton>
      )}
      <div className="flex min-w-0 flex-1 items-baseline gap-2.5">
        <h1 className="truncate text-[19px] font-semibold tracking-[-0.01em] text-fg">{title}</h1>
        {sub && <span className="truncate text-small text-faint">{sub}</span>}
      </div>
      {children}
    </header>
  );
}

/** Latest or by conversation: the two ways to read the timeline (g). */
/** The same button, and its key, in the same place on every view with unread twts. */
export function MarkReadButton(what: ReadRequest) {
  const mark = useMarkAllRead();
  useKeys({ "Shift+A": () => mark.mutate(what) });
  return (
    <IconButton label="Mark all read" keys="A" onClick={() => mark.mutate(what)}>
      <CheckCheck className="size-[18px]" strokeWidth={1.75} />
    </IconButton>
  );
}

/**
 * Latest and Conversations share one header, so it stays put between them.
 * Each says which it is: the address changes before the page does, and A
 * marks what's on screen.
 */
export function TimelineHeader({ grouped }: { grouped?: boolean }) {
  const reader = useReader();
  return (
    <PageHeader title="Timeline">
      <TimelineTabs />
      {!reader && <MarkReadButton view={grouped ? "conversations" : "timeline"} />}
    </PageHeader>
  );
}

function TimelineTabs() {
  const path = useRouterState({ select: (s) => s.location.pathname });
  const tab = (to: "/" | "/conversations", label: string) => (
    <Link
      to={to}
      search={(prev: Record<string, unknown>) => prev}
      aria-current={path === to ? "page" : undefined}
      className={cn(
        "h-8 rounded-[7px] px-3 text-small leading-8 transition-colors",
        path === to ? "bg-surface-2 font-medium text-fg shadow-[0_0_0_1px_var(--tx-border-strong)]" : "text-muted hover:text-fg",
      )}
    >
      {label}
    </Link>
  );
  return (
    <nav aria-label="Timeline" className="flex rounded-[9px] border border-line bg-surface p-0.5">
      {tab("/", "Latest")}
      {tab("/conversations", "Conversations")}
    </nav>
  );
}

export function Empty({ title, children }: { title: string; children?: ReactNode }) {
  return (
    <div className="mx-auto max-w-[360px] text-center">
      <h2 className="text-[17px] font-semibold text-fg">{title}</h2>
      {children && <div className="mt-2 text-small leading-relaxed text-muted">{children}</div>}
    </div>
  );
}
