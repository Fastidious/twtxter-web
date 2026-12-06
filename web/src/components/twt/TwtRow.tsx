import { Clock, CornerDownRight } from "lucide-react";
import { forwardRef, type ReactNode } from "react";
import { useReleaseHolds } from "@/api/actions";
import type { Conversation, FeedRef, Twt } from "@/api/types.gen";
import { cn } from "@/lib/cn";
import { countdown } from "@/lib/time";
import { useOpenTwt } from "@/lib/ui";
import { Author, Mention } from "./Author";
import { Avatar } from "./Avatar";
import { Embeds } from "./Embeds";
import { useInk } from "./ink";
import { RichText } from "./RichText";
import { TimeAgo, useNow } from "./TimeAgo";
import { TwtActions } from "./TwtActions";

/** "Replying to @lyse": who a reply's addressing mentions. */
export function ReplyContext({ to }: { to?: FeedRef[] }) {
  if (!to?.length) return null;
  return (
    <div className="mt-0.5 flex min-w-0 items-center gap-1.5 text-small text-faint">
      <CornerDownRight className="size-3.5 shrink-0" strokeWidth={1.75} />
      <span className="truncate">
        to{" "}
        {to.map((f, i) => (
          <span key={f.url}>
            {i > 0 && (i === to.length - 1 ? " and " : ", ")}
            <Mention nick={f.nick} url={f.url} feedId={f.id || undefined} handle={f.handle} ambiguous={f.ambiguous} />
          </span>
        ))}
      </span>
    </div>
  );
}

/** A held twt says when it goes out, and lets you send it now. */
export function HeldNote({ until }: { until: number }) {
  useNow();
  const release = useReleaseHolds();
  // Where the line runs out (a reply deep in a conversation, on a phone),
  // it breaks between phrases, and Send now goes under the text, whole.
  return (
    <div className="mt-1 flex items-start gap-2 text-small" onClick={(e) => e.stopPropagation()} onKeyDown={() => {}}>
      <span className="flex h-[1lh] shrink-0 items-center">
        <Clock className="size-3.5 text-accent" strokeWidth={2} />
      </span>
      <div className="flex min-w-0 flex-wrap items-baseline gap-x-[0.3em] text-muted">
        <span className="whitespace-nowrap">Not published yet.</span>
        <span className="mr-2 whitespace-nowrap">
          Sends in <span className="font-mono tabular-nums text-accent">{countdown(until)}</span>
        </span>
        <button
          type="button"
          onClick={() => release.mutate()}
          className="tap whitespace-nowrap font-medium text-accent hover:underline underline-offset-4"
        >
          Send now
        </button>
      </div>
    </div>
  );
}

// A twt a filter dims: faint text, which still reads at 4.5:1 (opacity
// can't, in every theme); links and mentions recede with it.
export const DIM = "text-faint [&_*]:text-faint! [&_img]:opacity-50";

type RowProps = {
  twt: Twt;
  selected?: boolean;
  // The list's one tab stop when nothing is selected yet (its first row).
  tabbable?: boolean;
  onSelect?: () => void;
  footer?: ReactNode;
};

/** A twt in a list. Clicking opens its conversation. */
export const TwtRow = forwardRef<HTMLElement, RowProps>(function TwtRow({ twt, selected, tabbable, onSelect, footer }, ref) {
  const open = useOpenTwt();
  const activate = () => {
    onSelect?.();
    open(twt.hash);
  };
  return (
    <article
      ref={ref}
      data-hash={twt.hash}
      aria-current={selected || undefined}
      onClick={activate}
      onKeyDown={(e) => e.key === "Enter" && e.target === e.currentTarget && activate()}
      // Roving focus: the selected row is the list's tab stop, j/k move
      // focus along with the selection, and focusing a row selects it.
      tabIndex={selected || tabbable ? 0 : -1}
      onFocus={(e) => e.target === e.currentTarget && !selected && onSelect?.()}
      className={cn(
        "group/row relative flex scroll-mt-16 scroll-mb-4 cursor-pointer gap-3.5 px-(--gutter) pt-3.5 pb-2 outline-none transition-colors duration-150",
        "focus-visible:shadow-[inset_0_0_0_2px_color-mix(in_oklab,var(--tx-border-focus)_55%,transparent)]",
        "hover:bg-[color-mix(in_oklab,var(--tx-surface-sel)_55%,transparent)]",
        selected && "bg-sel hover:bg-sel",
      )}
    >
      {!twt.state.read && <span aria-hidden className="absolute top-[18px] left-0 h-5 w-[3px] rounded-r-full bg-unread" />}
      {selected && <span aria-hidden className="absolute inset-y-0 right-0 w-px bg-line-strong" />}
      <Avatar feed={twt.feed} size={42} className="mt-0.5" />
      <div className="min-w-0 flex-1">
        <header className="flex items-baseline gap-2">
          <Author feed={twt.feed} />
          <TimeAgo ms={twt.createdAt} raw={twt.tsRaw} className="ml-auto pl-2" />
        </header>
        <ReplyContext to={twt.to} />
        {twt.state.held && <HeldNote until={twt.state.held.releaseAt} />}
        <RichText blocks={twt.body} className={cn("mt-1 text-twt text-fg", twt.state.dim && DIM)} />
        <Embeds embeds={twt.embeds} />
        <TwtActions twt={twt} className="mt-1.5" compact />
        {footer}
        {!twt.state.read && <span className="sr-only">Unread</span>}
      </div>
    </article>
  );
});

/** A conversation in the grouped timeline: how it started, and its latest reply. */
export const ConversationRow = forwardRef<
  HTMLElement,
  { conv: Conversation; selected?: boolean; tabbable?: boolean; onSelect?: () => void }
>(function ConversationRow({ conv, selected, tabbable, onSelect }, ref) {
  const open = useOpenTwt();
  const latest = conv.latest;
  const latestInk = useInk(latest?.feed.colorSeed ?? 0);
  const footer =
    latest && conv.replies > 0 ? (
      <button
        type="button"
        onClick={(e) => {
          e.stopPropagation();
          onSelect?.();
          open(latest.hash);
        }}
        className="mt-1 mb-1.5 flex w-full min-w-0 items-center gap-2 rounded-[8px] bg-surface/60 px-2.5 py-2 text-left text-small transition-colors hover:bg-surface-2"
      >
        <span className="flex shrink-0 -space-x-1.5">
          {conv.participants.slice(0, 4).map((p) => (
            <Avatar key={p.url} feed={p} size={18} className="ring-2 ring-canvas" />
          ))}
        </span>
        <span className="shrink-0 font-semibold" style={{ color: latestInk }}>
          {latest.feed.nick}
        </span>
        <span className="min-w-0 flex-1 truncate text-muted">{latest.snippet}</span>
        <span className="shrink-0 font-mono text-meta text-faint tabular-nums">
          {conv.replies} {conv.replies === 1 ? "reply" : "replies"}
        </span>
        {conv.unread > 0 && (
          <span className="size-1.5 shrink-0 rounded-full bg-unread" title={`${conv.unread} unread`}>
            <span className="sr-only">{conv.unread} unread</span>
          </span>
        )}
      </button>
    ) : null;
  if (!conv.root) {
    return (
      <article
        ref={ref}
        tabIndex={selected || tabbable ? 0 : -1}
        onFocus={(e) => e.target === e.currentTarget && !selected && onSelect?.()}
        className={cn(
          "px-(--gutter) py-3 outline-none focus-visible:shadow-[inset_0_0_0_2px_color-mix(in_oklab,var(--tx-border-focus)_55%,transparent)]",
          selected && "bg-sel",
        )}
      >
        <div className="rounded-[10px] border border-dashed border-line-strong px-3.5 py-3 text-small text-muted">
          A conversation that starts with a twt we haven't seen. <span className="font-mono text-faint">#{conv.rootHash}</span>
        </div>
        {footer}
      </article>
    );
  }
  return <TwtRow ref={ref} twt={conv.root} selected={selected} tabbable={tabbable} onSelect={onSelect} footer={footer} />;
});

/** Where the viewer stopped reading. */
export function Divider({ count }: { count: number }) {
  return (
    <div role="separator" className="flex items-center gap-3 px-(--gutter) py-2">
      <span className="h-px flex-1 bg-[color-mix(in_oklab,var(--tx-unread)_45%,transparent)]" />
      <span className="text-small font-medium text-unread">{count} new since you left</span>
      <span className="h-px w-8 bg-[color-mix(in_oklab,var(--tx-unread)_45%,transparent)]" />
    </div>
  );
}
