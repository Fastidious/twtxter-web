import { useQuery } from "@tanstack/react-query";
import { Link, useRouterState } from "@tanstack/react-router";
import { LogIn, Menu as MenuIcon, Settings, Shield } from "lucide-react";
import { Dialog as D } from "radix-ui";
import { type ComponentType, type ReactNode, useState } from "react";
import { countsQuery, sessionQuery } from "@/api/queries";
import { cn } from "@/lib/cn";
import { useReader, useSignInNext } from "@/lib/reader";
import { useToTop } from "@/lib/ui";
import { Avatar } from "../twt/Avatar";
import { nav, readerNav } from "./nav";

/**
 * Phones: every view, as the rail lists them on larger screens, in a sheet
 * the top bar opens. The tabs hold only five, so Conversations, Bookmarks,
 * Discover and Following live here. The sheet slides over the page, which
 * stays where it was.
 */
export function MobileMenu() {
  const [open, setOpen] = useState(false);
  const path = useRouterState({ select: (s) => s.location.pathname });
  const reader = useReader();
  const next = useSignInNext();
  const counts = useQuery({ ...countsQuery(), enabled: !reader }).data;
  const me = useQuery(sessionQuery()).data?.user;
  const close = () => setOpen(false);
  return (
    <D.Root open={open} onOpenChange={setOpen}>
      <D.Trigger asChild>
        {/* Phones only, so no tooltip: one would show as focus comes back to it. */}
        <button
          type="button"
          aria-label="Menu"
          className="tap absolute top-1/2 left-2 flex size-10 -translate-y-1/2 items-center justify-center rounded-[8px] text-muted active:bg-surface-2"
        >
          <MenuIcon className="size-[22px]" strokeWidth={1.75} />
        </button>
      </D.Trigger>
      <D.Portal>
        <D.Overlay className="sheet-overlay fixed inset-0 z-40 bg-[color-mix(in_oklab,var(--tx-canvas)_70%,transparent)] backdrop-blur-[2px]" />
        <D.Content
          aria-describedby={undefined}
          className="sheet fixed inset-y-0 left-0 z-50 flex w-[min(300px,84vw)] flex-col overflow-y-auto overscroll-contain border-r border-line-strong bg-surface pt-[env(safe-area-inset-top)] pb-[max(12px,env(safe-area-inset-bottom))] shadow-pop outline-none"
        >
          <D.Title className="sr-only">Menu</D.Title>
          {me && (
            <Link
              to="/f/$feedId"
              params={{ feedId: String(me.feed.id) }}
              onClick={close}
              className="flex items-center gap-3 border-b border-line px-4 py-4"
            >
              <Avatar feed={me.feed} size={40} />
              <span className="min-w-0 flex-1">
                <span className="block truncate font-semibold text-fg">{me.nick}</span>
                <span className="block truncate font-mono text-meta text-faint">{me.feed.url.replace(/^https?:\/\//, "")}</span>
              </span>
            </Link>
          )}
          <nav aria-label="All views" className="flex flex-col py-2">
            {(reader ? readerNav : nav).map((item) => {
              const n = item.count && counts ? counts[item.count] : 0;
              return (
                <Row
                  key={item.to}
                  to={item.to}
                  icon={item.icon}
                  on={item.to === "/" ? path === "/" : path.startsWith(item.to)}
                  onClick={close}
                  extra={
                    n > 0 && (
                      <>
                        <span className="sr-only">, {item.loud ? `${n} unread` : `${n} new`}</span>
                        <span
                          aria-hidden
                          className={cn(
                            "font-mono text-meta tabular-nums",
                            item.loud
                              ? "h-5 min-w-5 rounded-full bg-mention px-1 text-center leading-5 font-medium text-on-accent"
                              : "text-faint",
                          )}
                        >
                          {n > 999 ? "999+" : n}
                        </span>
                      </>
                    )
                  }
                >
                  {item.label}
                </Row>
              );
            })}
          </nav>
          <div className="mx-4 border-t border-line" />
          <div className="flex flex-col py-2">
            {reader ? (
              <Row to="/login" search={{ next }} icon={LogIn} on={false} onClick={close}>
                Sign in
              </Row>
            ) : (
              <Row to="/settings" icon={Settings} on={path.startsWith("/settings")} onClick={close}>
                Settings
              </Row>
            )}
            {me?.isAdmin && (
              <Row
                to="/admin"
                icon={Shield}
                on={path.startsWith("/admin")}
                onClick={close}
                extra={(counts?.admin ?? 0) > 0 && <span className="font-mono text-meta text-warn">{counts?.admin} waiting</span>}
              >
                Pod admin
              </Row>
            )}
          </div>
        </D.Content>
      </D.Portal>
    </D.Root>
  );
}

function Row({
  to,
  search,
  icon: Icon,
  on,
  onClick,
  extra,
  children,
}: {
  to: string;
  search?: Record<string, string | undefined>;
  icon: ComponentType<{ className?: string; strokeWidth?: number }>;
  on: boolean;
  onClick: () => void;
  extra?: ReactNode;
  children: ReactNode;
}) {
  const toTop = useToTop();
  return (
    <Link
      to={to}
      search={search}
      onClick={(e) => {
        onClick();
        toTop(to)(e);
      }}
      aria-current={on ? "page" : undefined}
      className={cn(
        "relative flex h-12 items-center gap-3.5 px-4 text-[16px]",
        on ? "font-semibold text-fg" : "text-muted active:bg-surface-2",
      )}
    >
      <Icon className="size-[22px] shrink-0" strokeWidth={on ? 2.25 : 1.75} />
      <span className="flex-1">{children}</span>
      {extra}
      {on && <span aria-hidden className="absolute top-2.5 bottom-2.5 left-0 w-[3px] rounded-r-full bg-accent" />}
    </Link>
  );
}
