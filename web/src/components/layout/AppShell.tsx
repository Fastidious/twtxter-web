import { useQuery } from "@tanstack/react-query";
import { Link, useNavigate, useRouterState } from "@tanstack/react-router";
import { PenLine, Settings } from "lucide-react";
import { type ReactNode, useEffect } from "react";
import { Toaster, toast } from "sonner";
import { signedOutPage } from "@/api/account";
import { useLiveEvents } from "@/api/events";
import { publicPage } from "@/api/public";
import { countsQuery, sessionQuery } from "@/api/queries";
import { cn } from "@/lib/cn";
import { useKeys } from "@/lib/keys";
import { usePrefs } from "@/lib/prefs";
import { usePresence } from "@/lib/presence";
import { useMobile, useToTop, useUI, useWide } from "@/lib/ui";
import { ComposerDialog } from "../composer/Composer";
import { TooltipProvider } from "../ui/primitives";
import { CommandPalette } from "./CommandPalette";
import { HelpDialog, RawDialog } from "./Dialogs";
import { Discovery } from "./Discovery";
import { MobileMenu } from "./MobileMenu";
import { NavRail, Wordmark } from "./NavRail";
import { nav } from "./nav";
import { PullToRefresh } from "./PullToRefresh";

/**
 * The frame: nav rail, one center column for every view (conversations
 * included), and quiet discovery on the right when there's room. Nothing
 * resizes as you move around.
 */
export function AppShell({ children }: { children: ReactNode }) {
  const wide = useWide();
  const mobile = useMobile();
  const navigate = useNavigate();
  const ui = useUI();
  const path = useRouterState({ select: (s) => s.location.pathname });
  const { mode } = usePrefs();
  const me = useQuery(sessionQuery()).data?.user;
  // Signing in, setting up, joining, and public pages signed out: none of
  // the app, nor its keys.
  const outside = signedOutPage(path) || (!me && publicPage(path));
  useLiveEvents(undefined, !!me);
  useOfflineNotice();
  usePresence(!!me);

  const go = (to: string) => () => navigate({ to });
  useKeys(
    {
      n: () => ui.openCompose({ kind: "new" }),
      "[Shift]+?": () => ui.setHelp(true),
      "$mod+k": () => ui.setPalette(true),
      "Control+p": () => ui.setPalette(true),
      "[Shift]+:": () => ui.setPalette(true),
      "/": () => navigate({ to: "/search" }),
      g: () => (path === "/" ? navigate({ to: "/conversations" }) : path === "/conversations" ? navigate({ to: "/" }) : false),
      ...Object.fromEntries(nav.map((n) => [n.key, go(n.to)])),
    },
    !outside,
  );

  const page = path.startsWith("/t/") || path.startsWith("/settings");
  // The design gallery and the signed-out pages have the whole window: no
  // rail, column or tabs.
  const bare = outside || path.startsWith("/_design");

  return (
    <TooltipProvider>
      {bare ? (
        children
      ) : (
        <>
          <a
            href="#content"
            className="sr-only z-50 rounded-[8px] bg-accent px-4 py-2.5 font-semibold text-on-accent focus:not-sr-only focus:fixed focus:top-3 focus:left-3"
          >
            Skip to content
          </a>
          <div className="flex min-h-dvh justify-center">
            {!mobile && <NavRail />}
            <main
              id="content"
              tabIndex={-1}
              className="relative w-full outline-none min-w-0 border-line pb-20 [--gutter:16px] md:w-[640px] md:shrink-0 md:border-x md:pb-0 md:[--gutter:20px]"
            >
              {mobile && !page && !path.startsWith("/f/") && <MobileHeader />}
              {children}
            </main>
            {wide && (
              <aside className="sticky top-0 h-dvh w-[360px] shrink-0 overflow-y-auto overscroll-contain px-6" aria-label="Discover">
                <Discovery />
              </aside>
            )}
          </div>
          {mobile && <BottomTabs />}
          <PullToRefresh />
        </>
      )}
      <ComposerDialog />
      <CommandPalette />
      <HelpDialog />
      <RawDialog />
      <Toaster
        position={mobile ? "top-center" : "bottom-left"}
        theme={mode}
        offset={mobile ? 12 : 24}
        toastOptions={{
          classNames: {
            toast: "!bg-surface !text-fg !border-line-strong !rounded-[12px] !shadow-pop !font-sans !text-small",
            description: "!text-muted",
          },
        }}
      />
    </TooltipProvider>
  );
}

function MobileHeader() {
  const toTop = useToTop();
  return (
    <div className="relative flex h-12 items-center justify-center border-b border-line">
      <MobileMenu />
      <Link to="/" onClick={toTop("/")} aria-label="twtxter, timeline" className="flex h-11 items-center px-3">
        <Wordmark />
      </Link>
    </div>
  );
}

/** Phones: the five views that matter most, and on the reading views a button to write. */
function BottomTabs() {
  const path = useRouterState({ select: (s) => s.location.pathname });
  const counts = useQuery(countsQuery()).data;
  const ui = useUI();
  const toTop = useToTop();
  // Only where people read twts as they come: the timeline, mentions and the pod.
  const writes = ["/", "/conversations", "/mentions", "/pod"].includes(path);
  const tabs = [
    ...nav.filter((n) => ["/", "/mentions", "/pod", "/search"].includes(n.to)),
    { to: "/settings", label: "Settings", icon: Settings, key: "", count: undefined },
  ];
  return (
    <>
      {writes && (
        <button
          type="button"
          aria-label="New twt"
          onClick={() => ui.openCompose({ kind: "new" })}
          className="fixed right-4 bottom-[calc(72px+env(safe-area-inset-bottom))] z-30 flex size-14 items-center justify-center rounded-[16px] bg-accent text-on-accent shadow-pop active:brightness-95"
        >
          <PenLine className="size-6" strokeWidth={2} />
        </button>
      )}
      <nav
        aria-label="Views"
        className="fixed inset-x-0 bottom-0 z-30 flex border-t border-line bg-[color-mix(in_oklab,var(--tx-canvas)_92%,transparent)] pb-[env(safe-area-inset-bottom)] backdrop-blur-md"
      >
        {tabs.map((t) => {
          const on = t.to === "/" ? path === "/" : path.startsWith(t.to);
          const n = t.count && counts ? counts[t.count] : 0;
          const Icon = t.icon;
          return (
            <Link
              key={t.to}
              to={t.to}
              onClick={toTop(t.to)}
              aria-label={n > 0 ? `${t.label}, ${n} new` : t.label}
              aria-current={on ? "page" : undefined}
              className={cn("relative flex h-14 flex-1 items-center justify-center", on ? "text-fg" : "text-faint")}
            >
              <Icon className="size-[23px]" strokeWidth={on ? 2.25 : 1.75} />
              {n > 0 && <span className="absolute top-3 left-[calc(50%+7px)] size-2 rounded-full bg-unread ring-2 ring-canvas" />}
              {/* Settings leads to the admin page, where certificates wait. */}
              {t.to === "/settings" && (counts?.admin ?? 0) > 0 && (
                <span className="absolute top-3 left-[calc(50%+7px)] size-2 rounded-full bg-warn ring-2 ring-canvas" />
              )}
            </Link>
          );
        })}
      </nav>
    </>
  );
}

/** Offline, a note that stays until the network is back, over the page. */
function useOfflineNotice() {
  useEffect(() => {
    const id = "offline";
    const show = () =>
      toast("You're offline", { id, description: "twtxter carries on when the connection is back.", duration: Number.POSITIVE_INFINITY });
    const hide = () => toast.dismiss(id);
    if (!navigator.onLine) show();
    window.addEventListener("offline", show);
    window.addEventListener("online", hide);
    return () => {
      window.removeEventListener("offline", show);
      window.removeEventListener("online", hide);
    };
  }, []);
}
