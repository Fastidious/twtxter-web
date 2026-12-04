import { useNavigate, useRouter } from "@tanstack/react-router";
import { createContext, type ReactNode, useCallback, useContext, useMemo, useState, useSyncExternalStore } from "react";
import type { Twt } from "@/api/types.gen";

/** What the composer is for. */
export type ComposeTarget = { kind: "new"; text?: string } | { kind: "reply"; twt: Twt; branch: boolean } | { kind: "edit"; twt: Twt };

type UI = {
  compose: ComposeTarget | null;
  openCompose: (t: ComposeTarget) => void;
  closeCompose: () => void;
  palette: boolean;
  setPalette: (o: boolean) => void;
  help: boolean;
  setHelp: (o: boolean) => void;
  raw: Twt | null;
  setRaw: (t: Twt | null) => void;
};

const UIContext = createContext<UI | null>(null);

export function UIProvider({ children }: { children: ReactNode }) {
  const [compose, setCompose] = useState<ComposeTarget | null>(null);
  const [palette, setPalette] = useState(false);
  const [help, setHelp] = useState(false);
  const [raw, setRaw] = useState<Twt | null>(null);
  const value = useMemo<UI>(
    () => ({
      compose,
      openCompose: setCompose,
      closeCompose: () => setCompose(null),
      palette,
      setPalette,
      help,
      setHelp,
      raw,
      setRaw,
    }),
    [compose, palette, help, raw],
  );
  return <UIContext.Provider value={value}>{children}</UIContext.Provider>;
}

export function useUI() {
  const ui = useContext(UIContext);
  if (!ui) throw new Error("useUI outside UIProvider");
  return ui;
}

// Breakpoints, matching the layout: the discovery column needs 1280px.
function useMedia(query: string) {
  return useSyncExternalStore(
    (cb) => {
      const m = window.matchMedia(query);
      m.addEventListener("change", cb);
      return () => m.removeEventListener("change", cb);
    },
    () => window.matchMedia(query).matches,
    () => false,
  );
}

export const useWide = () => useMedia("(min-width: 1280px)");
export const useMobile = () => useMedia("(max-width: 767px)");

/** Opens a twt's conversation, in place of the current view. */
export function useOpenTwt() {
  const navigate = useNavigate();
  return useCallback((hash: string) => navigate({ to: "/t/$hash", params: { hash } }), [navigate]);
}

/** Back to where you came from, or the timeline when the app opened here. */
export function useGoBack() {
  const router = useRouter();
  return useCallback(() => {
    if (router.history.canGoBack()) router.history.back();
    else router.navigate({ to: "/" });
  }, [router]);
}

export function useOpenFeed() {
  const navigate = useNavigate();
  return useCallback((id: number) => navigate({ to: "/f/$feedId", params: { feedId: String(id) } }), [navigate]);
}
