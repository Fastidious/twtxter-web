import { Link } from "@tanstack/react-router";
import { Bookmark, CheckCheck, Copy, Ellipsis, Flag, Reply, Trash2 } from "lucide-react";
import { type ReactNode, useLayoutEffect, useRef, useState } from "react";
import { toast } from "sonner";
import type { Attachment } from "@/components/composer/Attachments";
import { AttachmentList } from "@/components/composer/Attachments";
import { Wordmark } from "@/components/layout/NavRail";
import { Empty, PageHeader } from "@/components/layout/PageHeader";
import { Author } from "@/components/twt/Author";
import { Avatar } from "@/components/twt/Avatar";
import { useInk } from "@/components/twt/ink";
import { ListSkeleton, NewTwtsButton } from "@/components/twt/TwtList";
import { ConversationRow, Divider, HeldNote, TwtRow } from "@/components/twt/TwtRow";
import {
  Button,
  Dialog,
  IconButton,
  Kbd,
  Menu,
  MenuContent,
  MenuItem,
  MenuSeparator,
  MenuTrigger,
  Segmented,
  Spinner,
  Switch,
} from "@/components/ui/primitives";
import { cn } from "@/lib/cn";
import { hex, ratio } from "@/lib/contrast";
import { LookScope, type Theme, themes } from "@/lib/prefs";
import { useUI } from "@/lib/ui";
import { composeTargets, conversations, feeds, picture, sampleAuthors, twtStates } from "./fixtures";

export type View = "dark" | "light" | "both";

const sections = [
  ["color", "Color"],
  ["authors", "Authors"],
  ["type", "Type"],
  ["controls", "Controls"],
  ["twts", "Twts"],
  ["conversations", "Conversations"],
  ["composer", "Composer"],
  ["states", "Loading and empty"],
] as const;

/**
 * Every component in every state, in any theme, and dark beside light.
 * Opened at /_design; the theme and mode are in the URL.
 */
export function Gallery({ theme, view, onChange }: { theme: Theme; view: View; onChange: (p: { theme?: Theme; mode?: View }) => void }) {
  const modes: ("dark" | "light")[] = view === "both" ? ["dark", "light"] : [view];
  return (
    <LookScope theme={theme} mode={modes[0] ?? "dark"} className="min-h-dvh bg-canvas text-fg">
      {/* Sticky from tablets up; on a phone it would take half the screen. */}
      <header className="z-30 border-b border-line bg-canvas/90 backdrop-blur-md md:sticky md:top-0">
        <div className="mx-auto flex max-w-[1344px] flex-wrap items-center gap-x-5 gap-y-3 px-5 pt-3 pb-2">
          <Link to="/" aria-label="twtxter: back to the timeline" className="rounded-item">
            <Wordmark />
          </Link>
          <h1 className="text-small font-medium text-muted">Design system</h1>
          <div className="flex flex-wrap gap-2 max-sm:w-full sm:ml-auto">
            {/* Four themes don't fit a phone in one row: two by two there. */}
            <Segmented
              label="Theme"
              className="max-sm:grid max-sm:w-full max-sm:grid-cols-2"
              value={theme}
              options={themes.map((t) => ({ value: t.id, label: t.name }))}
              onChange={(v) => onChange({ theme: v })}
            />
            <Segmented
              label="Mode"
              className="max-sm:grid max-sm:w-full max-sm:grid-cols-3"
              value={view}
              options={[
                { value: "dark", label: "Dark" },
                { value: "light", label: "Light" },
                { value: "both", label: "Both" },
              ]}
              onChange={(v) => onChange({ mode: v })}
            />
          </div>
        </div>
        <nav aria-label="Sections" className="mx-auto flex max-w-[1344px] gap-1 overflow-x-auto px-4 pb-2">
          {sections.map(([id, label]) => (
            <a
              key={id}
              href={`#${id}`}
              className="shrink-0 rounded-item px-2 py-1.5 text-small text-muted hover:bg-surface-2 hover:text-fg"
            >
              {label}
            </a>
          ))}
        </nav>
      </header>
      <main
        id="content"
        className="mx-auto flex max-w-[1344px] items-start justify-center gap-6 px-0 py-6 sm:px-5 max-[1343px]:flex-col max-[1343px]:items-center"
      >
        {modes.map((mode, i) => (
          <LookScope
            key={mode}
            theme={theme}
            mode={mode}
            className="w-full max-w-[680px] border-line bg-sheet text-fg [--gutter:16px] sm:rounded-sheet sm:border md:[--gutter:20px]"
          >
            <Sheet
              anchors={i === 0}
              caption={modes.length > 1 ? (mode === "dark" ? "Dark" : "Light") : undefined}
              look={`${theme}:${mode}`}
            />
          </LookScope>
        ))}
      </main>
    </LookScope>
  );
}

function Sheet({ anchors, caption, look }: { anchors: boolean; caption?: string; look: string }) {
  return (
    <div>
      {caption && <div className="border-b border-line px-(--gutter) py-2.5 text-small font-medium text-muted">{caption}</div>}
      <Section
        id="color"
        anchors={anchors}
        title="Color"
        intro="Each theme sets these tokens. Ratios are against the surface twts sit on; text needs 4.5:1."
      >
        <Colors look={look} />
      </Section>
      <Section
        id="authors"
        anchors={anchors}
        title="Authors"
        intro="Every feed gets a stable color from its URL, readable on every surface."
      >
        <Authors />
      </Section>
      <Section
        id="type"
        anchors={anchors}
        title="Type"
        intro="Inter for what people write, IBM Plex Mono for what machines do: handles, times, hashes."
      >
        <TypeScale />
      </Section>
      <Section id="controls" anchors={anchors} title="Controls">
        <Controls />
      </Section>
      <Section id="twts" anchors={anchors} title="Twts" intro="A row in any list. Clicking opens its conversation." flush>
        <ul className="divide-y divide-line border-y border-line">
          {twtStates.map((s) => (
            <li key={s.twt.hash}>
              {s.name && <Caption name={s.name} note={s.note} />}
              <TwtRow twt={s.twt} selected={s.selected} />
            </li>
          ))}
          <li>
            <Caption name="Where you stopped" note="Between what's new and what you've read." />
            <Divider count={3} />
          </li>
        </ul>
      </Section>
      <Section
        id="conversations"
        anchors={anchors}
        title="Conversations"
        intro="The Conversations tab: one row per thread, newest activity first."
        flush
      >
        <ul className="divide-y divide-line border-y border-line">
          {conversations.map((c) => (
            <li key={c.conv.rootHash}>
              <Caption name={c.name} note={c.note} />
              <ConversationRow conv={c.conv} />
            </li>
          ))}
        </ul>
        <p className="px-(--gutter) pt-4 text-small text-muted">
          Threads are pages of their own: see{" "}
          <Link to="/t/$hash" params={{ hash: "44lyqxkzpfbf" }} className="text-link underline decoration-1 underline-offset-[3px]">
            the deep fixture thread
          </Link>{" "}
          in the mock, and press <Kbd>t</Kbd> there for the flat view.
        </p>
      </Section>
      <Section id="composer" anchors={anchors} title="Composer">
        <Composer />
      </Section>
      <Section id="states" anchors={anchors} title="Loading and empty" flush>
        <States />
      </Section>
    </div>
  );
}

function Section({
  id,
  anchors,
  title,
  intro,
  flush,
  children,
}: {
  id: string;
  anchors: boolean;
  title: string;
  intro?: string;
  flush?: boolean;
  children: ReactNode;
}) {
  return (
    <section id={anchors ? id : undefined} aria-label={title} className="scroll-mt-28 border-b border-line py-8 last:border-0">
      <div className="px-(--gutter)">
        <h2 className="text-title font-semibold tracking-[-0.01em] text-fg">{title}</h2>
        {intro && <p className="mt-1.5 max-w-[60ch] text-small text-muted">{intro}</p>}
      </div>
      <div className={cn("mt-5", !flush && "px-(--gutter)")}>{children}</div>
    </section>
  );
}

function Caption({ name, note }: { name: string; note: string }) {
  return (
    <div className="px-(--gutter) pt-3 text-meta text-faint">
      <span className="font-medium text-muted">{name}</span>
      {note && <span> · {note}</span>}
    </div>
  );
}

function Sub({ children }: { children: ReactNode }) {
  return <h3 className="mt-7 mb-3 text-small font-semibold text-fg first:mt-0">{children}</h3>;
}

// ── Color ────────────────────────────────────────────────────────────────

const surfaces = ["canvas", "surface", "surface-2", "surface-sel", "border", "border-strong", "border-focus", "accent-soft"];
const inks = ["text", "muted", "faint", "accent", "unread", "mention", "link", "warn", "error", "success"];
const pairs: [string, string][] = [
  ["on-accent", "accent"],
  ["code", "code-bg"],
];

function Colors({ look }: { look: string }) {
  const ref = useRef<HTMLDivElement>(null);
  const [tokens, setTokens] = useState<Record<string, string>>({});
  // The values in force here, read from the theme's own tokens.
  // biome-ignore lint/correctness/useExhaustiveDependencies: read again whenever the look changes
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    const css = getComputedStyle(el);
    const all = [...surfaces, ...inks, ...pairs.flat()];
    setTokens(Object.fromEntries(all.map((k) => [k, css.getPropertyValue(`--tx-${k}`).trim()])));
  }, [look]);
  const on = (fg: string, bg = "surface") => {
    const a = tokens[fg];
    const b = tokens[bg];
    return a?.startsWith("#") && b?.startsWith("#") ? `${ratio(hex(a), hex(b)).toFixed(1)}:1` : "";
  };
  return (
    <div ref={ref}>
      <Sub>Surfaces and lines</Sub>
      <div className="grid grid-cols-2 gap-2 sm:grid-cols-4">
        {surfaces.map((k) => (
          <div key={k} className="overflow-hidden rounded-card border border-line">
            <div className="h-12" style={{ background: `var(--tx-${k})` }} />
            <div className="border-t border-line px-2.5 py-2">
              <div className="font-mono text-meta text-fg">{k}</div>
              <div className="font-mono text-meta text-faint">{tokens[k]}</div>
            </div>
          </div>
        ))}
      </div>
      <Sub>Text and signals</Sub>
      <ul className="divide-y divide-line rounded-card border border-line">
        {inks.map((k) => (
          <li key={k} className="flex items-center gap-3 px-3 py-2.5">
            <span className="size-4 shrink-0 rounded-mark" style={{ background: `var(--tx-${k})` }} />
            <span className="w-28 shrink-0 font-mono text-meta text-fg">{k}</span>
            <span className="min-w-0 flex-1 truncate text-twt" style={{ color: `var(--tx-${k})` }}>
              Reading is the point
            </span>
            <span className="hidden font-mono text-meta text-faint sm:inline">{tokens[k]}</span>
            <span className="w-14 shrink-0 text-right font-mono text-meta text-muted tabular-nums">{on(k)}</span>
          </li>
        ))}
      </ul>
      <Sub>Pairs</Sub>
      <div className="flex flex-wrap gap-2">
        {pairs.map(([fg, bg]) => (
          <div key={fg} className="flex items-center gap-3 rounded-card border border-line px-3 py-2.5">
            <span
              className="rounded-item px-2.5 py-1 font-mono text-small"
              style={{ color: `var(--tx-${fg})`, background: `var(--tx-${bg})` }}
            >
              {fg} on {bg}
            </span>
            <span className="font-mono text-meta text-muted tabular-nums">{on(fg, bg)}</span>
          </div>
        ))}
      </div>
    </div>
  );
}

// ── Authors ──────────────────────────────────────────────────────────────

function Authors() {
  return (
    <>
      <div className="grid grid-cols-2 gap-x-4 gap-y-3 sm:grid-cols-3">
        {sampleAuthors.map((f) => (
          <AuthorChip key={f.url} feed={f} />
        ))}
      </div>
      <Sub>Avatars</Sub>
      <div className="flex flex-wrap items-end gap-4">
        {[48, 42, 40, 32, 22, 18].map((size) => (
          <div key={size} className="flex flex-col items-center gap-1.5">
            <Avatar feed={feeds.prologic} size={size} />
            <span className="font-mono text-meta text-faint">{size}</span>
          </div>
        ))}
        <div className="flex flex-col items-center gap-1.5">
          <Avatar feed={feeds.mika} size={42} />
          <span className="text-meta text-faint">none set</span>
        </div>
      </div>
      <Sub>Names</Sub>
      <div className="flex flex-col gap-2 text-twt">
        <Author feed={feeds.prologic} />
        <Author feed={feeds.xuu} />
        <Author feed={feeds.xuuPod} />
        <Author feed={feeds.newsbot} />
      </div>
    </>
  );
}

function AuthorChip({ feed }: { feed: (typeof sampleAuthors)[number] }) {
  const ink = useInk(feed.colorSeed);
  return (
    <div className="flex min-w-0 items-center gap-2.5">
      <Avatar feed={feed} size={28} />
      <span className="truncate font-semibold" style={{ color: ink }}>
        {feed.nick}
      </span>
    </div>
  );
}

// ── Type ─────────────────────────────────────────────────────────────────

// Whole class names, so Tailwind finds them.
const scale: { token: string; px: string; use: string; cls: string; mono?: boolean }[] = [
  { token: "display", px: "28", use: "Profile names", cls: "text-display font-semibold" },
  { token: "title", px: "21", use: "Page titles", cls: "text-title font-semibold" },
  { token: "lead", px: "17.5", use: "The composer", cls: "text-lead" },
  { token: "read", px: "16", use: "The twt a conversation opens on", cls: "text-read" },
  { token: "twt", px: "15", use: "Twts in lists", cls: "text-twt" },
  { token: "small", px: "13.5", use: "Controls, menus, notes", cls: "text-small" },
  { token: "meta", px: "12.5", use: "Handles, times, hashes", cls: "text-meta font-mono", mono: true },
];

function TypeScale() {
  return (
    <ul className="divide-y divide-line rounded-card border border-line">
      {scale.map((s) => (
        <li key={s.token} className="flex items-baseline gap-4 px-3 py-3">
          <span className="w-16 shrink-0 font-mono text-meta text-faint">
            {s.token}
            <br />
            {s.px}px
          </span>
          <span className="min-w-0 flex-1">
            <span className={cn("block truncate text-fg", s.cls)}>
              {s.mono ? "prologic.example · 2h · #q23rmjd" : "Plain text, from anywhere"}
            </span>
            <span className="text-meta text-faint">{s.use}</span>
          </span>
        </li>
      ))}
    </ul>
  );
}

// ── Controls ─────────────────────────────────────────────────────────────

function Controls() {
  const [on, setOn] = useState(true);
  const [seg, setSeg] = useState<"tree" | "flat">("tree");
  const [open, setOpen] = useState(false);
  return (
    <>
      <Sub>Buttons</Sub>
      <div className="flex flex-col gap-3">
        {(["primary", "outline", "quiet", "danger", "link"] as const).map((variant) => (
          <div key={variant} className="flex flex-wrap items-center gap-2">
            <span className="w-16 font-mono text-meta text-faint">{variant}</span>
            <Button variant={variant} size="sm">
              Follow
            </Button>
            <Button variant={variant} size="md">
              Follow
            </Button>
            <Button variant={variant} size="lg">
              Follow
            </Button>
            <Button variant={variant} size="md" disabled>
              Follow
            </Button>
          </div>
        ))}
      </div>
      <Sub>Icon buttons</Sub>
      <div className="flex flex-wrap items-center gap-2">
        <IconButton label="Reply" keys="r">
          <Reply className="size-[18px]" strokeWidth={1.75} />
        </IconButton>
        <IconButton label="Bookmarked" keys="b" active>
          <Bookmark className="size-[18px] fill-current" strokeWidth={1.75} />
        </IconButton>
        <IconButton label="Mark all read" keys="A">
          <CheckCheck className="size-[18px]" strokeWidth={1.75} />
        </IconButton>
        <IconButton label="Copy link">
          <Copy className="size-[18px]" strokeWidth={1.75} />
        </IconButton>
        <Menu>
          <MenuTrigger asChild>
            <IconButton label="More">
              <Ellipsis className="size-[18px]" strokeWidth={1.75} />
            </IconButton>
          </MenuTrigger>
          <MenuContent align="start">
            <MenuItem icon={<Reply />} keys="r" onSelect={() => {}}>
              Reply
            </MenuItem>
            <MenuItem icon={<Copy />} onSelect={() => {}}>
              Copy link
            </MenuItem>
            <MenuItem icon={<Flag />} disabled onSelect={() => {}}>
              Report (not on this pod)
            </MenuItem>
            <MenuSeparator />
            <MenuItem icon={<Trash2 />} danger keys="d" onSelect={() => {}}>
              Delete
            </MenuItem>
          </MenuContent>
        </Menu>
        <span className="text-small text-faint">Hover for names and keys; the last opens a menu.</span>
      </div>
      <Sub>Choosing</Sub>
      <div className="flex flex-wrap items-center gap-4">
        <Segmented
          label="Layout"
          value={seg}
          onChange={setSeg}
          options={[
            { value: "tree", label: "Tree" },
            { value: "flat", label: "Flat" },
          ]}
        />
        <span className="flex items-center gap-2.5 text-small text-fg">
          <Switch checked={on} onChange={setOn} label="Hide bots" />
          <span aria-hidden>Hide bots</span>
        </span>
        <span className="flex items-center gap-1.5 text-small text-muted">
          <Kbd>⌘</Kbd>
          <Kbd>K</Kbd> commands
        </span>
        <Spinner />
      </div>
      <Sub>Dialogs and notices</Sub>
      <div className="flex flex-wrap gap-2">
        <Button variant="outline" onClick={() => setOpen(true)}>
          Open a dialog
        </Button>
        <Button variant="outline" onClick={() => toast("Posted")}>
          Notice
        </Button>
        <Button variant="outline" onClick={() => toast.error("Couldn't reach prologic.example. It's retried every 10 minutes.")}>
          Error
        </Button>
        <Button
          variant="outline"
          onClick={() => toast("Unfollowed movq", { action: { label: "Undo", onClick: () => toast("Following movq again") } })}
        >
          With undo
        </Button>
      </div>
      <Dialog open={open} onOpenChange={setOpen} title="Unfollow movq?" className="top-[20vh] w-[min(420px,calc(100vw-32px))] p-5">
        <h2 className="text-lead font-semibold text-fg">Unfollow movq?</h2>
        <p className="mt-2 text-small text-muted">Their twts leave your timeline. Conversations you're in still show their replies.</p>
        <div className="mt-5 flex justify-end gap-2">
          <Button variant="quiet" onClick={() => setOpen(false)}>
            Cancel
          </Button>
          <Button variant="danger" onClick={() => setOpen(false)}>
            Unfollow
          </Button>
        </div>
      </Dialog>
    </>
  );
}

// ── Composer ─────────────────────────────────────────────────────────────

const attachments: Attachment[] = [
  { key: "up", preview: picture(1200, 800, 210), alt: "", status: "uploading", progress: 0.4 },
  { key: "proc", preview: picture(900, 1200, 330), alt: "", status: "uploading", progress: 1 },
  {
    key: "done",
    preview: picture(1000, 1000, 120),
    alt: "A green field under a late sun",
    status: "done",
    progress: 1,
  },
  {
    key: "fail",
    preview: picture(1600, 1000, 20),
    alt: "",
    status: "failed",
    progress: 0,
    error: "Couldn't reach the pod",
    file: new File([], "x.png"),
  },
];

function Composer() {
  const ui = useUI();
  return (
    <>
      <div className="flex flex-wrap gap-2">
        <Button variant="outline" onClick={() => ui.openCompose({ kind: "new" })}>
          New twt <Kbd>n</Kbd>
        </Button>
        <Button variant="outline" onClick={() => ui.openCompose({ kind: "reply", twt: composeTargets.reply, branch: false })}>
          Reply <Kbd>r</Kbd>
        </Button>
        <Button variant="outline" onClick={() => ui.openCompose({ kind: "reply", twt: composeTargets.reply, branch: true })}>
          Sub-thread <Kbd>R</Kbd>
        </Button>
        <Button variant="outline" onClick={() => ui.openCompose({ kind: "edit", twt: composeTargets.own })}>
          Edit <Kbd>e</Kbd>
        </Button>
      </div>
      <Sub>Images, as they upload</Sub>
      <p className="-mt-1 mb-1 text-small text-muted">
        Uploading, then processing on the pod, then ready to describe; and one that failed.
      </p>
      <AttachmentList items={attachments} onAlt={() => {}} onRemove={() => {}} onRetry={() => {}} onSend={() => {}} />
    </>
  );
}

// ── Loading and empty ────────────────────────────────────────────────────

function States() {
  return (
    <div className="flex flex-col gap-7">
      <Block title="New twts while you read">
        <div className="flex">
          <NewTwtsButton count={3} onClick={() => {}} />
        </div>
      </Block>
      <Block title="A held twt">
        <HeldNote until={Date.now() + 150_000} />
      </Block>
      {/* Static here: in the app it sticks to the top of the column. */}
      <Block title="Page header" flush>
        <div className="border-y border-line [&_header]:static">
          <PageHeader title="Following" sub="14 feeds" back />
        </div>
      </Block>
      <Block title="Loading" flush>
        <div className="border-y border-line">
          <ListSkeleton />
        </div>
      </Block>
      <Block title="Empty">
        <div className="rounded-card border border-line py-10">
          <Empty title="No bookmarks yet">
            Bookmark a twt to keep it here (or press <Kbd>b</Kbd>).
          </Empty>
        </div>
      </Block>
    </div>
  );
}

function Block({ title, flush, children }: { title: string; flush?: boolean; children: ReactNode }) {
  return (
    <div>
      <h3 className="mb-3 px-(--gutter) text-small font-semibold text-fg">{title}</h3>
      <div className={cn(!flush && "px-(--gutter)")}>{children}</div>
    </div>
  );
}
