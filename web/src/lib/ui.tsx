import { useQueryClient } from "@tanstack/react-query";
import { useNavigate, useRouter } from "@tanstack/react-router";
import {
  createContext,
  type MouseEvent,
  type ReactNode,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useState,
  useSyncExternalStore,
} from "react";
import { threadQuery } from "@/api/queries";
import type { FeedRef, Twt } from "@/api/types.gen";

/** What the composer is for. A new twt can start with a mention of someone. */
export type ComposeTarget =
  | { kind: "new"; text?: string; mention?: FeedRef }
  | { kind: "reply"; twt: Twt; branch: boolean }
  | { kind: "edit"; twt: Twt };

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
  /** A twt to delete, once confirmed. */
  deleting: Twt | null;
  setDeleting: (t: Twt | null) => void;
  /** A feed you follow, to give a name of your own. */
  renaming: FeedRef | null;
  setRenaming: (f: FeedRef | null) => void;
};

const UIContext = createContext<UI | null>(null);

export function UIProvider({ children }: { children: ReactNode }) {
  const [compose, setCompose] = useState<ComposeTarget | null>(null);
  const [palette, setPalette] = useState(false);
  const [help, setHelp] = useState(false);
  const [raw, setRaw] = useState<Twt | null>(null);
  const [deleting, setDeleting] = useState<Twt | null>(null);
  const [renaming, setRenaming] = useState<FeedRef | null>(null);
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
      deleting,
      setDeleting,
      renaming,
      setRenaming,
    }),
    [compose, palette, help, raw, deleting, renaming],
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
/** Below sm, dialogs such as the composer take the whole screen. */
export const useFullScreenDialogs = () => useMedia("(max-width: 639px)");

/** keyboard: whether an on-screen one is up. */
export type VisibleViewport = { top: number; height: number; keyboard: boolean };

/**
 * The part of the window the on-screen keyboard leaves. iOS covers the
 * bottom of the page with its keyboard rather than resizing it, so a
 * full-screen dialog sized to this keeps its bottom bar just above the
 * keyboard.
 */
export function useVisibleViewport(on: boolean) {
  const [box, setBox] = useState<VisibleViewport | null>(null);
  useEffect(() => {
    const vv = window.visualViewport;
    if (!on || !vv) return setBox(null);
    const update = () => setBox({ top: vv.offsetTop, height: vv.height, keyboard: window.innerHeight - vv.height > 120 });
    update();
    vv.addEventListener("resize", update);
    vv.addEventListener("scroll", update);
    return () => {
      vv.removeEventListener("resize", update);
      vv.removeEventListener("scroll", update);
    };
  }, [on]);
  return on ? box : null;
}

/**
 * Opens a twt's conversation, in place of the current view. The
 * conversation scrolls to the twt itself: the router's reset to the top
 * comes after it when the conversation is already loaded, and would undo
 * it. Back and forward still restore where you were.
 */
export function useOpenTwt() {
  const navigate = useNavigate();
  return useCallback((hash: string) => navigate({ to: "/t/$hash", params: { hash }, resetScroll: false }), [navigate]);
}

/**
 * An edit gives a twt a new hash, since the hash covers its text, and the
 * pod forgets the old one. A conversation open at the old hash moves to the
 * new one, drawn from what was on screen until the pod answers.
 */
export function useFollowEdit() {
  const router = useRouter();
  const qc = useQueryClient();
  return useCallback(
    (from: string, to: string) => {
      if (from === to || router.state.location.pathname !== `/t/${from}`) return;
      const was = qc.getQueryData(threadQuery(from).queryKey);
      if (was && !qc.getQueryData(threadQuery(to).queryKey)) {
        const re = (h: string) => (h === from ? to : h);
        const nodes = was.nodes.map((n) => ({ ...n, hash: re(n.hash), parent: n.parent && re(n.parent) }));
        qc.setQueryData(threadQuery(to).queryKey, { ...was, root: re(was.root), nodes });
      }
      // The edited twt stays where it was on screen.
      router.navigate({ to: "/t/$hash", params: { hash: to }, replace: true, resetScroll: false });
    },
    [router, qc],
  );
}

/** Back to where you came from, or the timeline when the app opened here. */
export function useGoBack() {
  const router = useRouter();
  return useCallback(() => {
    if (router.history.canGoBack()) router.history.back();
    else router.navigate({ to: "/" });
  }, [router]);
}

/**
 * For a link to a view: when that view is already open, a tap takes it back
 * to its top rather than nowhere. A click with a modifier (to open a new
 * tab, say) stays a link.
 */
export function useToTop() {
  const router = useRouter();
  return useCallback(
    (to: string) => (e: MouseEvent) => {
      const { pathname, searchStr } = router.state.location;
      if (pathname !== to || searchStr || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
      e.preventDefault();
      const still = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
      window.scrollTo({ top: 0, behavior: still ? "auto" : "smooth" });
    },
    [router],
  );
}

export function useOpenFeed() {
  const navigate = useNavigate();
  return useCallback((id: number) => navigate({ to: "/f/$feedId", params: { feedId: String(id) } }), [navigate]);
}
