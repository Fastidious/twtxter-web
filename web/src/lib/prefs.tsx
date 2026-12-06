import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { createContext, type ReactNode, useContext, useEffect, useMemo, useSyncExternalStore } from "react";
import { api } from "@/api/client";
import { sessionQuery } from "@/api/queries";
import type { Session, Settings } from "@/api/types.gen";

export type Theme = "twtxter" | "catppuccin" | "tokyonight" | "gruvbox";
export const themes: { id: Theme; name: string }[] = [
  { id: "twtxter", name: "twtxter" },
  { id: "catppuccin", name: "Catppuccin" },
  { id: "tokyonight", name: "Tokyo Night" },
  { id: "gruvbox", name: "Gruvbox" },
];

const defaults: Settings = {
  theme: "twtxter",
  mode: "auto",
  timeline: "chronological",
  threadView: "tree",
  markRead: "on-select",
  showDomain: "always",
  hideBots: false,
  holdSeconds: 0,
  softLimit: 0,
};

// The theme is also kept locally, so the first paint is right before the
// session loads.
const LOCAL = "twtxter.look";

export function bootLook() {
  try {
    const { theme, mode } = JSON.parse(localStorage.getItem(LOCAL) ?? "{}");
    applyLook(theme ?? "twtxter", mode ?? "auto");
  } catch {
    applyLook("twtxter", "auto");
  }
}

const media = typeof window !== "undefined" ? window.matchMedia("(prefers-color-scheme: dark)") : undefined;

function systemDark() {
  return media?.matches ?? true;
}

function applyLook(theme: string, mode: string) {
  const el = document.documentElement;
  const resolved = mode === "auto" ? (systemDark() ? "dark" : "light") : mode;
  el.dataset.theme = theme;
  el.dataset.mode = resolved;
  const meta = document.querySelector('meta[name="theme-color"]');
  if (meta) meta.setAttribute("content", getComputedStyle(el).getPropertyValue("--tx-canvas").trim());
}

type Prefs = {
  settings: Settings;
  theme: Theme;
  mode: "dark" | "light";
  update: (patch: Partial<Settings>) => void;
};

const PrefsContext = createContext<Prefs>({ settings: defaults, theme: "twtxter", mode: "dark", update: () => {} });

export function PrefsProvider({ children }: { children: ReactNode }) {
  const qc = useQueryClient();
  const session = useQuery(sessionQuery());
  const settings = session.data?.settings ?? defaults;
  const dark = useSyncExternalStore(
    (cb) => {
      media?.addEventListener("change", cb);
      return () => media?.removeEventListener("change", cb);
    },
    systemDark,
    () => true,
  );
  const mode: "dark" | "light" = settings.mode === "auto" ? (dark ? "dark" : "light") : (settings.mode as "dark" | "light");
  const theme = (themes.some((t) => t.id === settings.theme) ? settings.theme : "twtxter") as Theme;

  useEffect(() => {
    applyLook(theme, mode);
    localStorage.setItem(LOCAL, JSON.stringify({ theme, mode: settings.mode }));
  }, [theme, mode, settings.mode]);

  const signedIn = !!session.data?.user;
  const save = useMutation({
    // Signed out (a reader), what they change lasts as long as the tab.
    mutationFn: (patch: Partial<Settings>) =>
      signedIn ? api<Settings>("/api/me/settings", { method: "PUT", json: patch }) : Promise.resolve(undefined),
    onMutate: (patch) => {
      qc.setQueryData<Session>(["session"], (s) => (s ? { ...s, settings: { ...(s.settings ?? defaults), ...patch } } : s));
    },
  });

  const mutate = save.mutate;
  const value = useMemo<Prefs>(() => ({ settings, theme, mode, update: (p) => mutate(p) }), [settings, theme, mode, mutate]);
  return <PrefsContext.Provider value={value}>{children}</PrefsContext.Provider>;
}

export function usePrefs() {
  return useContext(PrefsContext);
}

/**
 * A subtree in another theme or mode: its tokens (scoped by the data
 * attributes) and its author colors. For the design gallery's side by side.
 * Portals (menus, tooltips, dialogs) still take the page's look.
 */
export function LookScope({
  theme,
  mode,
  children,
  className,
}: {
  theme: Theme;
  mode: "dark" | "light";
  children: ReactNode;
  className?: string;
}) {
  const outer = usePrefs();
  const value = useMemo<Prefs>(() => ({ ...outer, theme, mode }), [outer, theme, mode]);
  return (
    <PrefsContext.Provider value={value}>
      <div data-theme={theme} data-mode={mode} className={className}>
        {children}
      </div>
    </PrefsContext.Provider>
  );
}
