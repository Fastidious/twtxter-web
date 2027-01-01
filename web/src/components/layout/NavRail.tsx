import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate, useRouterState } from "@tanstack/react-router";
import { Keyboard, LogIn, LogOut, Moon, PenLine, Settings, Shield, Sun } from "lucide-react";
import { toast } from "sonner";
import { logout } from "@/api/account";
import { countsQuery, sessionQuery } from "@/api/queries";
import { address } from "@/lib/address";
import { cn } from "@/lib/cn";
import { usePrefs } from "@/lib/prefs";
import { useReader, useSignInNext } from "@/lib/reader";
import { useToTop, useUI, useWide } from "@/lib/ui";
import { Avatar } from "../twt/Avatar";
import { Menu, MenuContent, MenuItem, MenuSeparator, MenuTrigger, Tip } from "../ui/primitives";
import { NavCount } from "./NavCount";
import { nav, readerNav } from "./nav";

/** The word at the top: the pod's own, if its admins chose one. */
export const useWordmark = () => useQuery(sessionQuery()).data?.pod.wordmark || "twtxter";

/** The pod's mark: its word, and the terminal's block cursor, blinking, in amber. */
export function Wordmark({ compact }: { compact?: boolean }) {
  const word = useWordmark();
  return (
    <span className="flex min-w-0 items-center gap-[3px] text-[22px] font-semibold tracking-[-0.02em] text-fg">
      {!compact && <span className="truncate">{word}</span>}
      <span
        aria-hidden
        className={cn(
          "cursor-blink shrink-0 rounded-[2px] bg-accent",
          compact ? "h-[22px] w-[11px]" : "h-[21px] w-[10px] translate-y-[1px]",
        )}
      />
    </span>
  );
}

export function NavRail() {
  const path = useRouterState({ select: (s) => s.location.pathname });
  const reader = useReader();
  const wide = useWide();
  const next = useSignInNext();
  const counts = useQuery({ ...countsQuery(), enabled: !reader }).data;
  const me = useQuery(sessionQuery()).data?.user;
  const waiting = counts?.admin ?? 0; // certificates for an admin to review
  const ui = useUI();
  const { mode, update, settings } = usePrefs();
  const navigate = useNavigate();
  const qc = useQueryClient();
  const toTop = useToTop();
  const word = useWordmark();

  return (
    <nav
      aria-label="Views"
      className="sticky top-0 flex h-dvh w-[76px] shrink-0 flex-col items-center gap-0.5 pt-5 pb-[13px] min-[1440px]:w-[236px] min-[1440px]:items-stretch min-[1440px]:px-3"
    >
      <Link
        to="/"
        onClick={toTop("/")}
        className="mb-4 flex h-10 items-center justify-center px-3.5 min-[1440px]:justify-start"
        aria-label={`${word}, timeline`}
      >
        <span className="min-[1440px]:hidden">
          <Wordmark compact />
        </span>
        <span className="hidden min-w-0 min-[1440px]:block">
          <Wordmark />
        </span>
      </Link>

      {(reader ? readerNav : nav).map((item) => {
        const on = item.to === "/" ? path === "/" : path.startsWith(item.to);
        const n = item.count && counts ? counts[item.count] : 0;
        const Icon = item.icon;
        return (
          <Tip key={item.to} label={item.label} keys={item.key} side="right" railed>
            <Link
              to={item.to}
              onClick={toTop(item.to)}
              aria-current={on ? "page" : undefined}
              className={cn(
                "relative flex h-11 items-center gap-3.5 rounded-full px-3.5 transition-colors max-[1439px]:w-11 max-[1439px]:justify-center max-[1439px]:px-0 min-[1440px]:w-full",
                on ? "text-fg" : "text-muted hover:bg-sel hover:text-fg",
              )}
            >
              <span className="relative">
                <Icon className={cn("size-[22px]", on && "text-accent")} strokeWidth={on ? 2.25 : 1.75} />
                {n > 0 && (
                  <span className="absolute -top-1 -right-1.5 size-2 rounded-full bg-unread ring-2 ring-canvas min-[1440px]:hidden" />
                )}
              </span>
              {/* Below 1440px the rail shows icons only; the name stays for screen readers. */}
              <span className={cn("flex-1 text-[15.5px] max-[1439px]:sr-only", on && "font-semibold")}>{item.label}</span>
              {n > 0 && <span className="sr-only">, {item.loud ? `${n} unread` : `${n} new`}</span>}
              {n > 0 && <NavCount n={n} className="hidden min-[1440px]:flex" />}
            </Link>
          </Tip>
        );
      })}

      {reader ? (
        // Where a member writes, a reader signs in: unless the right
        // column is there, which says so already.
        !wide && (
          <Tip label="Sign in" side="right" railed>
            <Link
              to="/login"
              search={{ next }}
              className="mt-4 flex size-12 items-center justify-center gap-2 rounded-full bg-accent font-semibold text-on-accent transition hover:brightness-110 active:brightness-95 min-[1440px]:h-11 min-[1440px]:w-full"
            >
              <LogIn className="size-5" strokeWidth={2} />
              <span className="hidden min-[1440px]:inline">Sign in</span>
              <span className="sr-only min-[1440px]:hidden">Sign in</span>
            </Link>
          </Tip>
        )
      ) : (
        <Tip label="New twt" keys="n" side="right" railed>
          <button
            type="button"
            onClick={() => ui.openCompose({ kind: "new" })}
            className="mt-4 flex size-12 items-center justify-center gap-2 rounded-full bg-accent font-semibold text-on-accent transition hover:brightness-110 active:brightness-95 min-[1440px]:h-11 min-[1440px]:w-full"
          >
            <PenLine className="size-5" strokeWidth={2} />
            <span className="hidden min-[1440px]:inline">New twt</span>
          </button>
        </Tip>
      )}

      <div className="mt-auto flex flex-col items-center min-[1440px]:items-stretch">
        {me && (
          <Menu>
            <MenuTrigger asChild>
              <button
                type="button"
                className="flex items-center gap-3 rounded-pop p-2 text-left transition-colors hover:bg-sel data-[state=open]:bg-sel"
              >
                <span className="relative shrink-0">
                  <Avatar feed={me.feed} size={36} />
                  {waiting > 0 && <span className="absolute -top-0.5 -right-0.5 size-2.5 rounded-full bg-warn ring-2 ring-canvas" />}
                </span>
                {/* The visible text is the button's name; screen readers only below 1440px. */}
                <span className="min-w-0 flex-1 max-[1439px]:sr-only">
                  <span className="block truncate font-semibold text-fg">{me.nick}</span>
                  <span className="block truncate text-small text-faint">{address(me.feed)}</span>
                  <span className="sr-only">, your account{waiting > 0 && `, ${waiting} waiting for an admin`}</span>
                </span>
              </button>
            </MenuTrigger>
            <MenuContent align="start">
              <MenuItem icon={<PenLine />} onSelect={() => ui.openCompose({ kind: "new" })} keys="n">
                New twt
              </MenuItem>
              <MenuSeparator />
              <MenuItem icon={mode === "dark" ? <Sun /> : <Moon />} onSelect={() => update({ mode: mode === "dark" ? "light" : "dark" })}>
                {mode === "dark" ? "Light mode" : "Dark mode"}
                {settings.mode === "auto" && <span className="ml-1.5 text-faint">(now auto)</span>}
              </MenuItem>
              <MenuItem icon={<Keyboard />} keys="?" onSelect={() => ui.setHelp(true)}>
                Keyboard shortcuts
              </MenuItem>
              <MenuItem icon={<Settings />} onSelect={() => navigate({ to: "/settings" })}>
                Settings
              </MenuItem>
              {me.isAdmin && (
                <MenuItem icon={<Shield />} onSelect={() => navigate({ to: "/admin" })}>
                  Pod admin
                  {waiting > 0 && <span className="ml-1.5 font-mono text-meta text-warn">{waiting} waiting</span>}
                </MenuItem>
              )}
              <MenuSeparator />
              <MenuItem
                icon={<LogOut />}
                onSelect={() =>
                  logout(qc).then(
                    () => navigate({ to: "/", replace: true }),
                    () => toast.error("Couldn't sign out. Try again."),
                  )
                }
              >
                Sign out
              </MenuItem>
            </MenuContent>
          </Menu>
        )}
      </div>
    </nav>
  );
}
