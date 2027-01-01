import { useInfiniteQuery, useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { ArrowUp } from "lucide-react";
import { AnimatePresence, motion } from "motion/react";
import { type ReactNode, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useTwtState } from "@/api/actions";
import { clearNew, useNewCount } from "@/api/events";
import { conversationsQuery, feedTwtsQuery, type ListView, listQuery, searchQuery } from "@/api/queries";
import type { Conversation, Divider as DividerData, Page, Twt } from "@/api/types.gen";
import { cn } from "@/lib/cn";
import { useGap } from "@/lib/gap";
import { useKeys } from "@/lib/keys";
import { usePrefs } from "@/lib/prefs";
import { useReader } from "@/lib/reader";
import { useOpenTwt, useUI } from "@/lib/ui";
import { Spinner } from "../ui/primitives";
import { canChange, copy, permalink, useTwtCommands } from "./TwtActions";
import { ConversationRow, Divider, TwtRow } from "./TwtRow";

type Item = { key: string; twt?: Twt; conv?: Conversation };

// A list's conversations, by the key of their query: the timeline's, or
// the pod's (a reader's).
const groupedKey = (view: ListView) => (view === "pod" ? "pod-conversations" : "conversations");

// The selected row of each list, so coming back from a conversation lands
// where you left (the router restores the scroll position).
const lastSelected = new Map<string, string>();

/**
 * A list of twts (or of conversations) with infinite scroll, the "new since
 * you left" divider, the new-twts pill and twtxter's keys.
 */
export function TwtList({ view, grouped, empty }: { view: ListView; grouped?: boolean; empty: ReactNode }) {
  const plain = useInfiniteQuery({ ...listQuery(view), enabled: !grouped });
  const convs = useInfiniteQuery({ ...conversationsQuery(view === "pod" ? "pod" : "timeline"), enabled: !!grouped });
  const q = grouped ? convs : plain;
  const pages = (q.data?.pages ?? []) as Page<Twt | Conversation>[];
  const items: Item[] = useMemo(
    () =>
      grouped
        ? pages.flatMap((p) => (p.items as Conversation[]).map((c) => ({ key: c.rootHash, conv: c, twt: c.root ?? c.latest })))
        : pages.flatMap((p) => (p.items as Twt[]).map((t) => ({ key: t.hash, twt: t }))),
    [pages, grouped],
  );
  const divider = !grouped ? pages[0]?.divider : undefined;
  return <ListBody view={view} listKey={grouped ? groupedKey(view) : view} items={items} divider={divider} q={q} empty={empty} />;
}

/** A feed's own twts, on its profile. */
export function FeedTwtList({ id, archive, empty }: { id: number; archive?: boolean; empty: ReactNode }) {
  const q = useInfiniteQuery(feedTwtsQuery(id, archive));
  const items: Item[] = useMemo(() => (q.data?.pages ?? []).flatMap((p) => p.items.map((t) => ({ key: t.hash, twt: t }))), [q.data]);
  return <ListBody listKey={`feed:${id}:${archive ? "archive" : "twts"}`} items={items} q={q} empty={empty} />;
}

/** What a search finds, newest first. */
export function SearchTwtList({ q, empty }: { q: string; empty: ReactNode }) {
  const s = useInfiniteQuery(searchQuery(q));
  const items: Item[] = useMemo(() => (s.data?.pages ?? []).flatMap((p) => p.items.map((t) => ({ key: t.hash, twt: t }))), [s.data]);
  return <ListBody listKey={`search:${q}`} items={items} q={s} empty={empty} />;
}

function ListBody({
  view,
  listKey,
  items,
  divider,
  q,
  empty,
}: {
  view?: ListView;
  listKey: string;
  items: Item[];
  divider?: DividerData;
  q: {
    isPending: boolean;
    isError: boolean;
    hasNextPage: boolean;
    isFetchingNextPage: boolean;
    fetchNextPage: () => unknown;
    refetch: () => unknown;
  };
  empty: ReactNode;
}) {
  const [selected, setSelectedState] = useState<string | undefined>(() => lastSelected.get(listKey));
  // Back from a conversation: focus returns to the row it was opened from
  // (the router restores the scroll position).
  const restoreFocus = useRef(lastSelected.has(listKey));
  const setSelected = useCallback(
    (key: string) => {
      lastSelected.set(listKey, key);
      setSelectedState(key);
    },
    [listKey],
  );
  const rows = useRef(new Map<string, HTMLElement>());
  const open = useOpenTwt();
  const ui = useUI();
  const { settings } = usePrefs();
  const { markRead, toggleBookmark } = useTwtState();
  const { toggleFollow, rename, toggleMute, askDelete } = useTwtCommands();
  const navigate = useNavigate();
  const showNew = useShowNew(view);
  const reader = useReader();

  // biome-ignore lint/correctness/useExhaustiveDependencies: retried as rows arrive, until the row exists
  useEffect(() => {
    if (!restoreFocus.current || !selected) return;
    const el = rows.current.get(selected);
    if (!el) return;
    restoreFocus.current = false;
    el.focus({ preventScroll: true });
  }, [selected, items]);

  // "N new since you left" counts down as the new twts are read, here or
  // on another device, and goes with the last, as in twtxter. One the list
  // hasn't loaded yet is still unread.
  const left = useMemo(() => {
    if (!divider) return 0;
    const read = new Set(items.flatMap((it) => (it.twt?.state.read ? [it.twt.hash] : [])));
    return divider.count - divider.hashes.filter((h) => read.has(h)).length;
  }, [divider, items]);

  const index = items.findIndex((i) => i.key === selected || i.twt?.hash === selected);
  const current = index >= 0 ? items[index] : undefined;
  const keys = useMemo(() => items.map((i) => i.key), [items]);
  const gap = useGap(keys, current?.key ?? selected);
  // What j and space go on from, and k goes back from.
  const above = gap >= 0 ? gap - 1 : index;
  const below = gap >= 0 ? gap : index;

  const select = useCallback(
    (i: number, openIt = false) => {
      const it = items[Math.max(0, Math.min(items.length - 1, i))];
      if (!it) return;
      setSelected(it.key);
      const el = rows.current.get(it.key);
      el?.focus({ preventScroll: true });
      el?.scrollIntoView({ block: "nearest", behavior: "smooth" });
      if (it.twt && settings.markRead === "on-select") markRead(it.twt);
      if (openIt && it.twt) open(it.twt.hash);
    },
    [items, settings.markRead, markRead, open, setSelected],
  );

  const twt = current?.twt;
  useKeys({
    j: () => select(above + 1),
    ArrowDown: () => select(above + 1),
    k: () => select(below - 1),
    ArrowUp: () => select(below - 1),
    Home: () => select(0),
    End: () => select(items.length - 1),
    Enter: () => (twt ? select(index, true) : false),
    y: () => twt && copy(permalink(twt), "link"),
    x: () => twt && ui.setRaw(twt),
    ".": () => showNew(),
    // A reader reads: nothing is unread, nothing theirs to change.
    ...(reader
      ? { p: () => twt?.feed.local && navigate({ to: "/~{$nick}", params: { nick: twt.feed.nick } }) }
      : {
          Space: () => {
            const next = items.findIndex((it, i) => i > above && it.twt && !it.twt.state.read);
            const first = next >= 0 ? next : items.findIndex((it) => it.twt && !it.twt.state.read);
            if (first >= 0) select(first, true);
          },
          r: () => twt && ui.openCompose({ kind: "reply", twt, branch: false }),
          "Shift+R": () => twt && ui.openCompose({ kind: "reply", twt, branch: true }),
          b: () => twt && toggleBookmark(twt),
          u: () => twt && markRead(twt, !twt.state.read),
          e: () => twt && canChange(twt) && ui.openCompose({ kind: "edit", twt }),
          d: () => twt && askDelete(twt),
          // Once per press, however long it's held.
          f: (e) => twt && !e.repeat && toggleFollow(twt),
          m: (e) => twt && !e.repeat && toggleMute(twt),
          "Shift+N": () => twt && rename(twt),
          p: () => twt && navigate({ to: "/f/$feedId", params: { feedId: String(twt.feed.id) } }),
        }),
  });

  // Infinite scroll.
  const sentinel = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const el = sentinel.current;
    if (!el) return;
    const io = new IntersectionObserver(
      ([e]) => {
        if (e?.isIntersecting && q.hasNextPage && !q.isFetchingNextPage) q.fetchNextPage();
      },
      { rootMargin: "800px" },
    );
    io.observe(el);
    return () => io.disconnect();
  }, [q]);

  if (q.isPending) return <ListSkeleton />;
  if (q.isError) {
    return (
      <div className="px-(--gutter) py-16 text-center text-muted">
        <p>This list didn't load.</p>
        <button type="button" onClick={() => q.refetch()} className="mt-2 font-medium text-accent hover:underline underline-offset-4">
          Try again
        </button>
      </div>
    );
  }
  // A page can come back empty with more after it (an archive still
  // loading, a filter hiding a run of twts): keep reading until it ends.
  if (!items.length && !q.hasNextPage) return <div className="px-6 py-20">{empty}</div>;

  return (
    <div className="relative">
      {view && <NewPill view={view} />}
      <div className="divide-y divide-line">
        {items.map((it, i) => (
          <div key={it.key}>
            {left > 0 && it.twt?.hash === divider?.afterHash && <Divider count={left} />}
            {it.conv ? (
              <ConversationRow
                ref={(el) => {
                  if (el) rows.current.set(it.key, el);
                }}
                conv={it.conv}
                selected={selected === it.key}
                tabbable={index < 0 && i === 0}
                onSelect={() => setSelected(it.key)}
              />
            ) : it.twt ? (
              <TwtRow
                ref={(el) => {
                  if (el) rows.current.set(it.key, el);
                }}
                twt={it.twt}
                selected={selected === it.key}
                tabbable={index < 0 && i === 0}
                onSelect={() => {
                  setSelected(it.key);
                  if (it.twt && settings.markRead === "on-select") markRead(it.twt);
                }}
              />
            ) : null}
          </div>
        ))}
      </div>
      <div ref={sentinel} className="flex h-24 items-center justify-center">
        {q.isFetchingNextPage ? (
          <Spinner />
        ) : !q.hasNextPage ? (
          <span className="font-mono text-meta text-faint">That's everything.</span>
        ) : null}
      </div>
    </div>
  );
}

/** "3 new twts": new arrivals wait here instead of shifting what you read. */
/** Brings in the twts that arrived since the list loaded, from the top. */
function useShowNew(view: ListView | undefined) {
  const qc = useQueryClient();
  return useCallback(() => {
    if (!view) return;
    clearNew(view);
    qc.resetQueries({ queryKey: ["list", view] });
    qc.resetQueries({ queryKey: ["list", groupedKey(view)] });
    window.scrollTo({ top: 0, behavior: "smooth" });
  }, [view, qc]);
}

function NewPill({ view }: { view: ListView }) {
  const count = useNewCount(view);
  const showNew = useShowNew(view);
  const label = `${count} new ${count === 1 ? "twt" : "twts"}`;
  return (
    <>
      {/* Said once per change, politely, for screen readers. */}
      <div aria-live="polite" className="sr-only">
        {count > 0 ? label : ""}
      </div>
      <AnimatePresence>
        {count > 0 && (
          <motion.div
            initial={{ y: -12, opacity: 0 }}
            animate={{ y: 0, opacity: 1 }}
            exit={{ y: -12, opacity: 0 }}
            transition={{ type: "spring", stiffness: 420, damping: 32 }}
            className="pointer-events-none sticky top-[calc(var(--head)+8px)] z-20 flex h-0 justify-center"
          >
            <NewTwtsButton count={count} onClick={showNew} className="pointer-events-auto mt-3" />
          </motion.div>
        )}
      </AnimatePresence>
    </>
  );
}

/** The "N new twts" pill itself. */
export function NewTwtsButton({ count, onClick, className }: { count: number; onClick: () => void; className?: string }) {
  return (
    <button
      type="button"
      onClick={onClick}
      aria-keyshortcuts="."
      className={cn(
        "flex h-9 items-center gap-2 rounded-full bg-accent px-4 text-small font-medium text-on-accent shadow-pop transition hover:brightness-110",
        className,
      )}
    >
      <ArrowUp className="size-4" strokeWidth={2.25} />
      {count} new {count === 1 ? "twt" : "twts"}
    </button>
  );
}

export function ListSkeleton() {
  return (
    <div aria-busy className="divide-y divide-line">
      {[0, 1, 2, 3, 4, 5].map((i) => (
        <div key={i} className="flex gap-3.5 px-(--gutter) py-4">
          <div className="size-[42px] shrink-0 animate-pulse rounded-item bg-surface-2" />
          <div className="flex-1 space-y-2.5 pt-1">
            <div className="h-3 w-40 animate-pulse rounded bg-surface-2" />
            <div className="h-3 w-full animate-pulse rounded bg-surface-2" style={{ animationDelay: `${i * 80}ms` }} />
            <div className="h-3 w-2/3 animate-pulse rounded bg-surface-2" />
          </div>
        </div>
      ))}
    </div>
  );
}
