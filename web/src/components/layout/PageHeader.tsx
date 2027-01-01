import { Link, useMatch, useNavigate, useRouterState } from "@tanstack/react-router";
import { ArrowLeft, CheckCheck } from "lucide-react";
import { type ReactNode, useEffect, useState } from "react";
import { useMarkAllRead } from "@/api/actions";
import type { ReadRequest } from "@/api/types.gen";
import { cn } from "@/lib/cn";
import { useKeys } from "@/lib/keys";
import { useReader } from "@/lib/reader";
import { useGoBack } from "@/lib/ui";
import { IconButton } from "../ui/primitives";
import { Slider } from "../ui/Slider";

/** The sticky title bar of the feed column. */
export function PageHeader({ title, sub, back, children }: { title: ReactNode; sub?: ReactNode; back?: boolean; children?: ReactNode }) {
  const goBack = useGoBack();
  return (
    <header className="glass lid sticky top-0 z-20 flex h-14 items-center gap-3 border-b border-line px-(--gutter) md:top-[calc(var(--above)+1px)]">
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

/** Over Latest and Conversations both. A marks what's on screen: the address changes before the page does. */
export function TimelineHeader() {
  const reader = useReader();
  const grouped = !!useMatch({ from: "/_timeline/conversations", shouldThrow: false });
  return (
    <PageHeader title="Timeline">
      <TimelineTabs />
      {!reader && <MarkReadButton view={grouped ? "conversations" : "timeline"} />}
    </PageHeader>
  );
}

function TimelineTabs() {
  const path = useRouterState({ select: (s) => s.location.pathname });
  const navigate = useNavigate();
  // The one clicked, until the address says so too.
  const [picked, setPicked] = useState<string>();
  // biome-ignore lint/correctness/useExhaustiveDependencies: any new address settles it
  useEffect(() => setPicked(undefined), [path]);
  const on = picked ?? path;
  const tab = (to: "/" | "/conversations", label: string) => (
    <Link
      to={to}
      search={(prev: Record<string, unknown>) => prev}
      aria-current={on === to ? "page" : undefined}
      data-on={on === to || undefined}
      onClick={(e) => {
        // In a new tab or window: the browser's to do.
        if (e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
        e.preventDefault();
        if (on === to) return;
        // The pill first, and the page once it's on its way: drawing all
        // those twts would hold up its start.
        setPicked(to);
        afterPaint(() => navigate({ to, search: (prev: Record<string, unknown>) => prev }));
      }}
      className={cn(
        "relative h-8 rounded-full px-3 text-small leading-8 font-medium transition-colors",
        on === to ? "text-fg" : "text-muted hover:text-fg",
      )}
    >
      {label}
    </Link>
  );
  return (
    <nav aria-label="Timeline" className="relative flex rounded-full border border-line bg-canvas p-0.5">
      <Slider at={on} />
      {tab("/", "Latest")}
      {tab("/conversations", "Conversations")}
    </nav>
  );
}

/** Runs it once what just changed is on screen. */
function afterPaint(run: () => void) {
  requestAnimationFrame(() => setTimeout(run));
}

export function Empty({ title, children }: { title: string; children?: ReactNode }) {
  return (
    <div className="mx-auto max-w-[360px] text-center">
      <h2 className="text-[17px] font-semibold text-fg">{title}</h2>
      {children && <div className="mt-2 text-small leading-relaxed text-muted">{children}</div>}
    </div>
  );
}
