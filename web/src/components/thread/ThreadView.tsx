import { useQuery } from "@tanstack/react-query";
import { Link, useNavigate, useRouter } from "@tanstack/react-router";
import { ArrowLeft, Bell, BellOff, ChevronRight, CornerDownRight, Ellipsis, FoldVertical, ListTree, Rows3, ZoomIn } from "lucide-react";
import { type CSSProperties, useEffect, useMemo, useRef, useState } from "react";
import { useTwtState } from "@/api/actions";
import { ApiError } from "@/api/client";
import { sessionQuery, threadQuery } from "@/api/queries";
import { useMuteThread } from "@/api/reading";
import type { Thread, ThreadNode, Twt } from "@/api/types.gen";
import { cn } from "@/lib/cn";
import { latest } from "@/lib/edits";
import { useGap } from "@/lib/gap";
import { useKeys } from "@/lib/keys";
import { usePrefs } from "@/lib/prefs";
import { useReader } from "@/lib/reader";
import { fullTime } from "@/lib/time";
import { useGoBack, useUI } from "@/lib/ui";
import { writtenBody } from "@/lib/written";
import { MarkReadButton } from "../layout/PageHeader";
import { Author } from "../twt/Author";
import { Avatar } from "../twt/Avatar";
import { Embeds } from "../twt/Embeds";
import { useInks } from "../twt/ink";
import { RichText } from "../twt/RichText";
import { TimeAgo } from "../twt/TimeAgo";
import { canChange, copy, permalink, TwtActions, useTwtCommands } from "../twt/TwtActions";
import { DIM, HeldNote } from "../twt/TwtRow";
import { IconButton, Menu, MenuContent, MenuItem, MenuTrigger, Spinner } from "../ui/primitives";
import { Slider } from "../ui/Slider";
import { type Lit, layout, litRails, MAX_DEPTH, pathTo, type Rail, type Row } from "./layout";
import { useZoom } from "./zoom";

// Geometry, in px. The rail for level k runs through the center of the
// avatars at depth k.
// Tree geometry. The gutter (--pad, the column's --gutter), the indent
// per level (--ind) and the rails' width (--rail, set for the screen by
// lib/rails.ts) are CSS variables; the indent is smaller on phones so four
// levels still fit in 320px.
const AV = 32;
const TOP = 12;
const CY = TOP + AV / 2;
const indent = (depth: number) => `calc(var(--pad) + ${depth} * var(--ind))`;
const railX = (level: number) => `calc(var(--pad) + ${level} * var(--ind) + ${AV / 2}px - var(--rail) / 2)`;
// From a rail to 4px short of the reply's avatar.
const elbowW = `calc(var(--ind) - ${AV / 2 + 4}px + var(--rail) / 2)`;

/**
 * A conversation as twtxter draws it: a tree with guide rails, tinted with
 * the color of whoever is being answered. It takes the center column in
 * place of the view it was opened from.
 */
export function ThreadView({ hash }: { hash: string }) {
  const now = latest(hash);
  const q = useQuery(threadQuery(now));
  const navigate = useNavigate();
  // Edited since it was opened, or since the entry Back led to: the address
  // follows, and the twt stays where it was on screen.
  useEffect(() => {
    if (now !== hash) navigate({ to: "/t/$hash", params: { hash: now }, state: true, replace: true, resetScroll: false });
  }, [now, hash, navigate]);
  if (q.isPending) {
    return (
      <div className="flex h-64 items-center justify-center">
        <Spinner />
      </div>
    );
  }
  if (q.error instanceof ApiError && q.error.problem.status === 404) {
    // Signed out, a hash the pod hasn't seen, or a twt it doesn't show
    // readers; trying again won't change that.
    return (
      <div className="px-6 py-16 text-center text-muted">
        <p>
          The pod has no twt <span className="font-mono text-meta text-faint">#{hash}</span> to show.
        </p>
        <Link to="/" className="mt-2 inline-block font-medium text-accent underline-offset-4 hover:underline">
          Go to the timeline
        </Link>
      </div>
    );
  }
  if (q.isError || !q.data) {
    return (
      <div className="px-6 py-16 text-center text-muted">
        <p>This conversation didn't load.</p>
        <button type="button" onClick={() => q.refetch()} className="mt-2 font-medium text-accent underline-offset-4 hover:underline">
          Try again
        </button>
      </div>
    );
  }
  // Keyed by thread so fold state starts fresh for each one.
  return <ThreadBody key={q.data.root} thread={q.data} hash={hash} />;
}

function ThreadBody({ thread, hash }: { thread: Thread; hash: string }) {
  const target = latest(hash);
  const { settings, update } = usePrefs();
  const flat = settings.threadView === "flat";
  const ui = useUI();
  const goBack = useGoBack();
  const navigate = useNavigate();
  const { markRead, toggleBookmark } = useTwtState();
  const { toggleFollow, rename, toggleMute, askDelete } = useTwtCommands();
  const me = useQuery(sessionQuery()).data?.user;
  const reader = useReader();
  const inks = useInks();
  const muteThread = useMuteThread();

  const nodes = thread.nodes;
  const byHash = useMemo(() => new Map(nodes.map((n) => [n.hash, n])), [nodes]);
  const [hover, setHover] = useState<string>();
  const [folded, setFolded] = useState<Set<string>>(() => new Set());
  const { zoom, zoomTo: goTo, over, asked } = useZoom(thread, hash);

  const rows = useMemo(() => (flat ? [] : layout(nodes, { zoom, folded })), [flat, nodes, zoom, folded]);
  // A twt, or the nearest one above it that's drawn.
  const drawn = (h: string) => {
    const at = new Set(rows.map((r) => r.node.hash));
    return pathTo(nodes, h).findLast((n) => at.has(n.hash))?.hash ?? zoom;
  };
  const [picked, setFocus] = useState(() => (flat ? target : asked && zoom !== thread.root ? zoom : drawn(target)));
  const focus = latest(picked);
  // Which twt a zoom in this view was for: Back and Forward weren't.
  const went = useRef<string>(undefined);
  const [was, setWas] = useState({ target, zoom });
  const opened = latest(was.target) !== target;
  const zoomed = latest(was.zoom) !== zoom;
  if (opened || zoomed) {
    setWas({ target, zoom });
    if (opened) setFocus(target);
    // Zoomed out, the twt it was zoomed into, where it is in the conversation.
    else if (!flat) setFocus(went.current === zoom ? zoom : drawn(latest(was.zoom)));
  }

  const ordered = useMemo(() => (flat ? [...nodes].sort((a, b) => (a.twt?.createdAt ?? 0) - (b.twt?.createdAt ?? 0)) : []), [flat, nodes]);
  const visible: ThreadNode[] = flat ? ordered : rows.flatMap((r) => (r.kind === "twt" ? [r.node] : []));
  const lit = useMemo(() => litRails(rows, hover ?? focus), [rows, hover, focus]);

  // The focused twt is read once it's on screen.
  const focusTwt = byHash.get(focus)?.twt;
  // biome-ignore lint/correctness/useExhaustiveDependencies: once per twt focused, not on every patch of it
  useEffect(() => {
    if (focusTwt && settings.markRead === "on-select") markRead(focusTwt);
  }, [focusTwt?.hash]);

  const refs = useRef(new Map<string, HTMLElement>());
  const first = useRef(true);
  // biome-ignore lint/correctness/useExhaustiveDependencies: switching layout or zoom moves the focused row
  useEffect(() => {
    const el = refs.current.get(focus);
    if (!el) return;
    // The focused twt takes DOM focus too, so a screen reader follows j/k.
    (el.tagName === "ARTICLE" ? el : el.querySelector<HTMLElement>("article"))?.focus({ preventScroll: true });
    el.scrollIntoView({ block: first.current ? "center" : "nearest", behavior: first.current ? "instant" : "smooth" });
    first.current = false;
  }, [focus, flat, zoom]);
  // Back scrolls to where the page was left, once it's drawn; the focused
  // twt may have been elsewhere.
  const focusRef = useRef(focus);
  focusRef.current = focus;
  const router = useRouter();
  useEffect(
    () =>
      router.subscribe("onRendered", ({ fromLocation: from, toLocation: to }) => {
        if (from?.pathname !== to.pathname || from.state.zoom === to.state.zoom) return;
        refs.current.get(focusRef.current)?.scrollIntoView({ block: "nearest", behavior: "instant" });
      }),
    [router],
  );

  const gap = useGap(
    visible.map((n) => n.hash),
    focus,
  );
  const move = (d: number) => {
    const i = gap < 0 ? visible.findIndex((n) => n.hash === focus) : d > 0 ? gap - 1 : gap;
    const n = visible[Math.max(0, Math.min(visible.length - 1, i + d))];
    if (n) setFocus(n.hash);
  };
  const fold = (h: string, on: boolean) =>
    setFolded((s) => {
      const next = new Set(s);
      if (on) next.add(h);
      else next.delete(h);
      return next;
    });
  const hasKids = (h: string) => nodes.some((n) => n.parent === h);
  const zoomTo = (h: string) => {
    went.current = h === thread.root ? undefined : h;
    goTo(h);
  };
  const zoomOut = () => zoomTo(byHash.get(zoom)?.parent ?? thread.root);
  const toggleFlat = () => {
    update({ threadView: flat ? "tree" : "flat" });
    // Flat, nothing is zoomed, and Back would seem to do nothing.
    if (!flat && over !== undefined) router.history.back();
  };

  const t = focusTwt;
  useKeys({
    j: () => move(1),
    ArrowDown: () => move(1),
    k: () => move(-1),
    ArrowUp: () => move(-1),
    Home: () => move(-visible.length),
    End: () => move(visible.length),
    h: () => {
      if (!flat && hasKids(focus) && !folded.has(focus)) fold(focus, true);
      else {
        const p = byHash.get(focus)?.parent;
        if (p && visible.some((n) => n.hash === p)) setFocus(p);
      }
    },
    l: () => folded.has(focus) && fold(focus, false),
    ArrowRight: () => folded.has(focus) && fold(focus, false),
    z: () => !flat && zoomTo(focus),
    "Shift+Z": () => !flat && zoomOut(),
    t: toggleFlat,
    y: () => t && copy(permalink(t), "link"),
    x: () => t && ui.setRaw(t),
    Escape: goBack,
    // A reader reads: nothing theirs to write or change.
    ...(reader
      ? { p: () => t?.feed.local && navigate({ to: "/~{$nick}", params: { nick: t.feed.nick } }) }
      : {
          r: () => t && ui.openCompose({ kind: "reply", twt: t, branch: false }),
          "Shift+R": () => t && ui.openCompose({ kind: "reply", twt: t, branch: true }),
          b: () => t && toggleBookmark(t),
          u: () => t && markRead(t, !t.state.read),
          e: () => t && canChange(t) && ui.openCompose({ kind: "edit", twt: t }),
          d: () => t && askDelete(t),
          // Once per press, however long it's held.
          f: (e) => t && !e.repeat && toggleFollow(t),
          m: (e) => t && !e.repeat && toggleMute(t),
          "Shift+N": () => t && rename(t),
          p: () => t && navigate({ to: "/f/$feedId", params: { feedId: String(t.feed.id) } }),
        }),
  });

  const root = byHash.get(thread.root)?.twt;
  const participants = useMemo(() => {
    const seen = new Map<string, Twt["feed"]>();
    for (const n of nodes) if (n.twt && !seen.has(n.twt.feed.url)) seen.set(n.twt.feed.url, n.twt.feed);
    return [...seen.values()];
  }, [nodes]);
  // The twts here that aren't the root: a root the pod never saw counts for nothing.
  const replies = nodes.filter((n) => n.twt && n.hash !== thread.root).length;
  const replyTo = t ?? root;
  const crumbs = zoom === thread.root ? [] : pathTo(nodes, zoom);

  return (
    <div
      className={cn(
        "flex min-h-full flex-1 flex-col [--ind:24px] [--pad:var(--gutter)] md:[--ind:28px]",
        // How much is pinned above the replies, so a reply scrolled to clears it.
        crumbs.length > 0 && !flat ? "[--pinned:calc(var(--head)+44px)]" : "[--pinned:var(--head)]",
      )}
    >
      <header className="glass lid sticky top-0 z-20 flex h-14 shrink-0 items-center gap-3 max-[359px]:gap-1.5 border-b border-line px-(--gutter) md:top-[calc(var(--above)+1px)]">
        <IconButton label="Back" keys="esc" onClick={goBack} className="-ml-2">
          <ArrowLeft className="size-[18px]" strokeWidth={1.75} />
        </IconButton>
        <div className="flex min-w-0 flex-1 items-baseline gap-2.5">
          <h1 className="text-[19px] font-semibold tracking-[-0.01em] text-fg">Conversation</h1>
          <span className="truncate text-small text-faint tabular-nums">
            {replies === 0
              ? "No replies yet"
              : `${replies} ${replies === 1 ? "reply" : "replies"} · ${participants.length} ${participants.length === 1 ? "person" : "people"}`}
          </span>
        </div>
        <div
          className="relative flex items-center rounded-full border border-line bg-canvas p-0.5"
          role="radiogroup"
          aria-label="Thread layout"
        >
          <Slider at={flat ? "flat" : "tree"} className="shadow-none" />
          <ViewToggle on={!flat} label="Tree" keys="t" onClick={() => flat && toggleFlat()}>
            <ListTree className="size-4" strokeWidth={1.75} />
          </ViewToggle>
          <ViewToggle on={flat} label="Flat, oldest first" keys="t" onClick={() => !flat && toggleFlat()}>
            <Rows3 className="size-4" strokeWidth={1.75} />
          </ViewToggle>
        </div>
        {!reader && (
          <IconButton
            label="Mute this conversation"
            active={thread.muted}
            onClick={() => muteThread.mutate({ hash: thread.root, on: !thread.muted })}
          >
            {thread.muted ? <BellOff className="size-[18px]" strokeWidth={1.75} /> : <Bell className="size-[18px]" strokeWidth={1.75} />}
          </IconButton>
        )}
        {!reader && <MarkReadButton view="thread" hash={thread.root} />}
      </header>

      {crumbs.length > 0 && !flat && <Crumbs ancestors={crumbs.slice(0, -1)} inks={inks} onZoom={(c) => zoomTo(c.hash)} onUp={zoomOut} />}

      <div className={cn("flex-1 pb-4", !flat && "rails-draw", replyTo && me && "max-md:pb-24")} onPointerLeave={() => setHover(undefined)}>
        {flat
          ? ordered.map((n, i) => (
              <FlatRow
                key={n.hash}
                node={n}
                parent={n.parent ? byHash.get(n.parent) : undefined}
                prev={ordered[i - 1]}
                root={n.hash === thread.root}
                focused={focus === n.hash}
                onFocus={() => setFocus(n.hash)}
                refs={refs.current}
              />
            ))
          : rows.map((r, i) =>
              r.kind === "more" ? (
                <MoreRow key={`more-${r.node.hash}`} row={r} index={i} lit={lit} inks={inks} onZoom={() => zoomTo(r.node.hash)} />
              ) : (
                <TreeRow
                  key={r.node.hash}
                  row={r}
                  index={i}
                  root={r.node.hash === thread.root}
                  focused={focus === r.node.hash}
                  lit={lit}
                  inks={inks}
                  onFocus={() => setFocus(r.node.hash)}
                  onHover={(on) => setHover(on ? r.node.hash : undefined)}
                  onFold={(on) => fold(r.node.hash, on)}
                  onView={r.depth > 0 ? () => zoomTo(r.node.hash) : undefined}
                  refs={refs.current}
                />
              ),
            )}
      </div>

      {replyTo && me && (
        <div
          className={cn(
            "glass sticky bottom-0 z-10 border-t border-line px-(--gutter) py-3",
            // Phones: docked on the tabs. Fixed like them, because iOS Safari
            // places sticky and fixed against different viewports while its
            // toolbar floats, leaving a gap between the two.
            "max-md:fixed max-md:inset-x-0 max-md:bottom-[calc(57px+var(--safe-bottom))] max-md:z-30",
          )}
        >
          <button
            type="button"
            onClick={() => ui.openCompose({ kind: "reply", twt: replyTo, branch: false })}
            className="flex h-11 w-full items-center gap-3 rounded-full border border-line-strong bg-canvas px-3 text-left text-muted transition-colors hover:border-accent/60"
          >
            <Avatar feed={me.feed} size={24} />
            <span className="flex-1 truncate">
              Reply to <span style={{ color: inks(replyTo.feed.colorSeed) }}>{replyTo.feed.nick}</span>
            </span>
            <span className="keyhint font-mono text-meta text-faint">r</span>
          </button>
        </div>
      )}
    </div>
  );
}

type Crumb = ReturnType<typeof pathTo>[number];

/**
 * Where a zoomed branch starts, on one line: the top of the conversation,
 * the nearest levels, and the ones between behind "…" (one nearest level
 * on phones, two above).
 */
function Crumbs({
  ancestors,
  inks,
  onZoom,
  onUp,
}: {
  ancestors: Crumb[];
  inks: (seed: number) => string;
  onZoom: (c: Crumb) => void;
  onUp: () => void;
}) {
  const n = ancestors.length;
  // Indexes folded into "…": the middle ones, keeping the first and the last (phones) or last two.
  const phone = n > 2 ? range(1, n - 1) : [];
  const wide = n > 3 ? range(1, n - 2) : [];
  const crumb = (c: Crumb) => (
    <button
      type="button"
      onClick={() => onZoom(c)}
      className="tap flex min-w-0 items-center gap-1.5 rounded-full px-1.5 py-1 text-muted transition-colors hover:bg-surface-2 hover:text-fg"
    >
      {c.twt ? <Avatar feed={c.twt.feed} size={18} /> : null}
      <span className="min-w-[3ch] truncate font-medium" style={{ color: c.twt ? inks(c.twt.feed.colorSeed) : undefined }}>
        {c.twt?.feed.nick ?? "unknown"}
      </span>
    </button>
  );
  const sep = <ChevronRight aria-hidden className="size-3.5 shrink-0 text-faint" />;
  const more = (hidden: number[], className: string) =>
    hidden.length > 0 && (
      <span className={cn("flex shrink-0 items-center gap-1", className)}>
        {sep}
        <Menu>
          <MenuTrigger asChild>
            <button
              type="button"
              aria-label={`${hidden.length} more ${hidden.length === 1 ? "level" : "levels"}`}
              className="tap flex h-7 items-center rounded-full px-1.5 text-faint transition-colors hover:bg-surface-2 hover:text-fg"
            >
              <Ellipsis className="size-4" strokeWidth={1.75} />
            </button>
          </MenuTrigger>
          <MenuContent align="start">
            {hidden.map((i) => {
              const c = ancestors[i] as Crumb;
              return (
                <MenuItem key={c.hash} icon={c.twt ? <Avatar feed={c.twt.feed} size={18} /> : undefined} onSelect={() => onZoom(c)}>
                  <span style={{ color: c.twt ? inks(c.twt.feed.colorSeed) : undefined }}>{c.twt?.feed.nick ?? "unknown"}</span>
                </MenuItem>
              );
            })}
          </MenuContent>
        </Menu>
      </span>
    );

  return (
    <nav
      aria-label="Where this branch starts"
      className="glass sticky top-(--head) z-10 flex h-11 items-center gap-2 border-b border-line pr-[calc(var(--gutter)-8px)] pl-[calc(var(--gutter)-6px)] text-small"
    >
      <div className="flex min-w-0 flex-1 items-center gap-1 overflow-hidden whitespace-nowrap">
        {ancestors.map((c, i) => (
          <span
            key={c.hash}
            className={cn(
              "flex min-w-0 items-center gap-1",
              // The nearest level keeps its name longest; the top gives way first.
              i === n - 1 ? "max-w-[10rem] shrink-0" : i === 0 ? "shrink-[4]" : "shrink",
              phone.includes(i) && "max-md:hidden",
              wide.includes(i) && "md:hidden",
            )}
          >
            {i > 0 && sep}
            {crumb(c)}
            {i === 0 && more(phone, "md:hidden")}
            {i === 0 && more(wide, "max-md:hidden")}
          </span>
        ))}
        <span className="flex shrink-0 items-center gap-1 max-md:hidden [@media(hover:none)]:hidden">
          {sep}
          <span className="px-1.5 text-faint">this branch</span>
        </span>
      </div>
      <button type="button" onClick={onUp} className="tap shrink-0 rounded-full px-2 py-1 font-medium text-accent hover:bg-surface-2">
        Up<span className="max-[359px]:hidden"> one level</span> <span className="keyhint font-mono text-meta text-faint">Z</span>
      </button>
    </nav>
  );
}

const range = (from: number, to: number) => Array.from({ length: Math.max(0, to - from) }, (_, k) => from + k);

function ViewToggle({
  on,
  label,
  keys,
  onClick,
  children,
}: {
  on: boolean;
  label: string;
  keys: string;
  onClick: () => void;
  children: React.ReactNode;
}) {
  return (
    <IconButton
      label={label}
      keys={keys}
      role="radio"
      aria-checked={on}
      data-on={on || undefined}
      onClick={onClick}
      className={cn("relative size-7 rounded-full", on ? "text-fg hover:bg-transparent hover:text-fg" : "text-faint")}
    >
      {children}
    </IconButton>
  );
}

type RowCommon = {
  index: number;
  lit: (rail: Rail, row: number) => Lit;
  inks: (seed: number) => string;
};

function Rails({ rails, index, lit, inks, cy = CY }: RowCommon & { rails: Rail[]; cy?: number }) {
  return (
    <>
      {rails.map((r) => {
        const state = lit(r, index);
        const style = { "--ink": inks(r.ink) } as CSSProperties;
        const x = railX(r.level);
        if (r.kind === "through") {
          return (
            <span
              key={`t${r.level}`}
              aria-hidden
              className={cn("rail", state === 2 && "branch-hot")}
              style={{ ...style, left: x, top: 0, bottom: 0 }}
            />
          );
        }
        if (r.kind === "kids") {
          return (
            <span
              key={`k${r.level}`}
              aria-hidden
              className={cn("rail", state >= 1 && "branch-hot")}
              style={{ ...style, left: x, top: TOP + AV + 6, bottom: 0 }}
            />
          );
        }
        // An elbow lights up only into the node on the path; for an
        // earlier sibling, only the line running past it does.
        return (
          <span key={`e${r.level}`}>
            <span
              aria-hidden
              className={cn("rail-elbow", state === 1 && "branch-hot")}
              style={{ ...style, left: x, top: 0, height: `calc(${cy}px + var(--rail) / 2)`, width: elbowW }}
            />
            {r.continues && (
              <span
                aria-hidden
                className={cn("rail", state === 2 && "branch-hot")}
                style={{ ...style, left: x, top: state === 2 ? 0 : cy - 2, bottom: 0 }}
              />
            )}
          </span>
        );
      })}
    </>
  );
}

function TreeRow({
  row,
  index,
  root,
  focused,
  lit,
  inks,
  onFocus,
  onHover,
  onFold,
  onView,
  refs,
}: RowCommon & {
  row: Extract<Row, { kind: "twt" }>;
  root: boolean;
  focused: boolean;
  onFocus: () => void;
  onHover: (on: boolean) => void;
  onFold: (on: boolean) => void;
  onView?: () => void;
  refs: Map<string, HTMLElement>;
}) {
  const t = row.node.twt;
  return (
    <div
      ref={(el) => {
        if (el) refs.set(row.node.hash, el);
      }}
      className="relative scroll-mt-[calc(var(--pinned)+16px)] scroll-mb-24"
      style={{ "--row": index } as CSSProperties}
      onPointerEnter={() => onHover(true)}
    >
      <Rails rails={row.rails} index={index} lit={lit} inks={inks} />
      <article
        aria-current={focused || undefined}
        tabIndex={focused ? 0 : -1}
        onClick={onFocus}
        onFocus={(e) => e.target === e.currentTarget && !focused && onFocus()}
        onKeyDown={() => {}}
        className={cn(
          "group/trow relative flex gap-3 pt-3 pr-(--gutter) pb-1 outline-none transition-colors",
          "focus-visible:shadow-[inset_0_0_0_2px_color-mix(in_oklab,var(--tx-border-focus)_55%,transparent)]",
          focused ? "bg-sel" : "hover:bg-[color-mix(in_oklab,var(--tx-surface-sel)_45%,transparent)]",
        )}
        style={{ paddingLeft: indent(row.depth) }}
      >
        {t ? <Avatar feed={t.feed} size={AV} /> : <Missing />}
        <div className="min-w-0 flex-1 pb-1">
          {t ? (
            <TwtBody twt={t} root={root} />
          ) : (
            <p className="pt-1.5 text-small text-muted">
              A twt this pod hasn't seen. Others answer it. <span className="font-mono text-meta text-faint">#{row.node.hash}</span>
            </p>
          )}
          {t && (
            <div className="flex items-center gap-1 max-[359px]:gap-0">
              <TwtActions twt={t} onView={onView} className="mt-0.5 max-[359px]:gap-0" />
              {row.childCount > 0 && !row.folded && (
                <IconButton
                  label="Hide replies"
                  keys="h"
                  onClick={(e) => {
                    e.stopPropagation();
                    onFold(true);
                  }}
                  className={cn(
                    "mt-0.5 opacity-0 transition-opacity group-hover/trow:opacity-100 focus-visible:opacity-100 [@media(hover:none)]:opacity-100",
                    // The smallest phones have no room for it this deep, where
                    // the replies are one row ("3 more replies") already.
                    row.depth >= MAX_DEPTH && "max-[359px]:hidden",
                  )}
                >
                  <FoldVertical className="size-4" strokeWidth={1.75} />
                </IconButton>
              )}
            </div>
          )}
          {row.folded > 0 && (
            <button
              type="button"
              onClick={(e) => {
                e.stopPropagation();
                onFold(false);
              }}
              className="mb-1.5 flex items-center gap-2 rounded-full border border-line-strong px-3 py-1 text-small text-muted transition-colors hover:border-accent/60 hover:text-fg"
            >
              Show {row.folded} hidden {row.folded === 1 ? "reply" : "replies"}
            </button>
          )}
        </div>
      </article>
    </div>
  );
}

function TwtBody({ twt, root, context }: { twt: Twt; root: boolean; context?: React.ReactNode }) {
  return (
    <>
      <header className="flex items-baseline gap-2">
        <Author feed={twt.feed} />
        <TimeAgo ms={twt.createdAt} raw={twt.tsRaw} className="ml-auto pl-2" />
      </header>
      {context}
      {twt.state.held && <HeldNote until={twt.state.held.releaseAt} />}
      <RichText blocks={writtenBody(twt)} className={cn("mt-0.5 text-fg", root ? "text-read" : "text-twt", twt.state.dim && DIM)} />
      <Embeds embeds={twt.embeds} />
      {root && (
        <div className="mt-2 flex gap-3 font-mono text-meta text-faint">
          <time dateTime={new Date(twt.createdAt).toISOString()}>{fullTime(twt.createdAt)}</time>
          <span title="This twt's hash">#{twt.hash}</span>
        </div>
      )}
    </>
  );
}

function Missing() {
  return <span aria-hidden className="size-8 shrink-0 rounded-[8px] border border-dashed border-line-strong" />;
}

function MoreRow({ row, index, lit, inks, onZoom }: RowCommon & { row: Extract<Row, { kind: "more" }>; onZoom: () => void }) {
  return (
    <div className="relative" style={{ "--row": index } as CSSProperties}>
      {/* The elbow meets the button's middle: py-2 plus half of h-8. */}
      <Rails rails={row.rails} index={index} lit={lit} inks={inks} cy={8 + 16} />
      <div style={{ paddingLeft: indent(row.depth) }} className="py-2 pr-(--gutter)">
        <button
          type="button"
          onClick={onZoom}
          className="flex h-8 max-w-full items-center gap-2 rounded-full border border-line-strong px-3 text-small font-medium whitespace-nowrap text-fg transition-colors hover:border-accent/60 hover:bg-surface-2"
        >
          <ZoomIn className="size-4 shrink-0 text-accent" strokeWidth={1.75} />
          <span className="truncate">
            {row.hidden} more {row.hidden === 1 ? "reply" : "replies"}
            <span className="max-md:hidden"> in this branch</span>
          </span>
          <span className="keyhint font-mono text-meta text-faint">z</span>
        </button>
      </div>
    </div>
  );
}

function FlatRow({
  node,
  parent,
  prev,
  root,
  focused,
  onFocus,
  refs,
}: {
  node: ThreadNode;
  parent?: ThreadNode;
  prev?: ThreadNode;
  root: boolean;
  focused: boolean;
  onFocus: () => void;
  refs: Map<string, HTMLElement>;
}) {
  const t = node.twt;
  const inks = useInks();
  if (!t) return null;
  // Say what this answers unless it's the twt right above.
  const answers = parent && parent.hash !== prev?.hash ? parent.twt : undefined;
  return (
    <article
      ref={(el) => {
        if (el) refs.set(node.hash, el);
      }}
      aria-current={focused || undefined}
      tabIndex={focused ? 0 : -1}
      onClick={onFocus}
      onFocus={(e) => e.target === e.currentTarget && !focused && onFocus()}
      onKeyDown={() => {}}
      className={cn(
        "flex scroll-mt-[calc(var(--pinned)+16px)] scroll-mb-24 gap-3 border-b border-line px-(--gutter) pt-3 pb-1 outline-none",
        "focus-visible:shadow-[inset_0_0_0_2px_color-mix(in_oklab,var(--tx-border-focus)_55%,transparent)]",
        focused ? "bg-sel" : "hover:bg-[color-mix(in_oklab,var(--tx-surface-sel)_45%,transparent)]",
      )}
    >
      <Avatar feed={t.feed} size={AV} />
      <div className="min-w-0 flex-1 pb-1">
        <TwtBody
          twt={t}
          root={root}
          context={
            answers && (
              <div className="mt-0.5 flex min-w-0 items-center gap-1.5 text-small text-faint">
                <CornerDownRight className="size-3.5 shrink-0" strokeWidth={1.75} />
                <span className="shrink-0 font-medium" style={{ color: inks(answers.feed.colorSeed) }}>
                  {answers.feed.nick}
                </span>
                <span className="truncate">{answers.snippet}</span>
              </div>
            )
          }
        />
        <TwtActions twt={t} className="mt-0.5" />
      </div>
    </article>
  );
}
