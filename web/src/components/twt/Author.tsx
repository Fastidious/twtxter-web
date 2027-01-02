import { useQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import type { ReactNode } from "react";
import { useFollow } from "@/api/actions";
import { cardQuery } from "@/api/queries";
import { useOpenFeedURL } from "@/api/reading";
import type { FeedRef } from "@/api/types.gen";
import { address } from "@/lib/address";
import { cn } from "@/lib/cn";
import { usePrefs } from "@/lib/prefs";
import { useReader } from "@/lib/reader";
import { Button, Hover, Spinner } from "../ui/primitives";
import { Avatar } from "./Avatar";
import { useInk } from "./ink";

/**
 * Whether a nick carries its handle. Nicks aren't unique, so headers show
 * the domain by default; inline places only when the nick is ambiguous.
 */
export function useShowHandle(feed: Pick<FeedRef, "ambiguous" | "handle">, inline: boolean) {
  const { settings } = usePrefs();
  if (!feed.handle) return false;
  switch (settings.showDomain) {
    case "never":
      return false;
    case "ambiguous":
      return feed.ambiguous;
  }
  return !inline || feed.ambiguous;
}

/** A twt's author: the nick in their ink, then the handle. */
export function Author({
  feed,
  className,
  card = true,
  link = true,
}: {
  feed: FeedRef;
  className?: string;
  card?: boolean;
  link?: boolean;
}) {
  const ink = useInk(feed.colorSeed, feed.url);
  const show = useShowHandle(feed, false);
  // A reader sees the pages of the people here, at their public address;
  // a feed from elsewhere is a name.
  const reader = useReader();
  const linked = !!feed.id && link && (!reader || !!feed.local);
  const cls = "tap-sm -my-[3px] shrink-0 py-[3px] font-semibold decoration-1 underline-offset-[3px] hover:underline";
  const name = !linked ? (
    <span className="shrink-0 font-semibold" style={{ color: ink }}>
      {feed.nick}
    </span>
  ) : reader ? (
    <Link to="/~{$nick}" params={{ nick: feed.nick }} onClick={(e) => e.stopPropagation()} className={cls} style={{ color: ink }}>
      {feed.nick}
    </Link>
  ) : (
    <Link to="/f/$feedId" params={{ feedId: String(feed.id) }} onClick={(e) => e.stopPropagation()} className={cls} style={{ color: ink }}>
      {feed.nick}
    </Link>
  );
  return (
    <span className={cn("flex min-w-0 items-baseline gap-2", className)}>
      {card && linked ? <Hover trigger={name}>{<FeedCard id={feed.id} />}</Hover> : name}
      {show && <span className="truncate text-faint">{feed.handle}</span>}
      {feed.bot && (
        <span className="rounded-mark border border-line-strong px-1 font-mono text-[10.5px] text-faint" title="An automated feed">
          bot
        </span>
      )}
    </span>
  );
}

/** An inline @mention. */
export function Mention({
  nick,
  url,
  feedId,
  handle,
  ambiguous,
}: {
  nick: string;
  url?: string;
  feedId?: number;
  handle?: string;
  ambiguous?: boolean;
}) {
  const ink = useInk(0, url);
  const show = useShowHandle({ handle: handle ?? "", ambiguous: !!ambiguous }, true);
  const reader = useReader();
  const label = (
    <>
      @{nick}
      {show && <span className="font-normal text-faint">@{handle}</span>}
    </>
  );
  // A reader can't open feeds, nor peek at new ones: a mention is a name.
  if (reader) {
    return (
      <span className="font-medium" style={{ color: ink }}>
        {label}
      </span>
    );
  }
  if (!feedId) {
    if (url) return <UnknownMention url={url} label={label} color={ink} />;
    return <span className="font-medium">{label}</span>;
  }
  return (
    <Hover
      trigger={
        <Link
          to="/f/$feedId"
          params={{ feedId: String(feedId) }}
          onClick={(e) => e.stopPropagation()}
          className="font-medium decoration-1 underline-offset-[3px] hover:underline"
          style={{ color: ink }}
        >
          {label}
        </Link>
      }
    >
      <FeedCard id={feedId} />
    </Hover>
  );
}

/** A mention of a feed the pod doesn't know yet: opening it peeks at it. */
function UnknownMention({ url, label, color }: { url: string; label: ReactNode; color: string }) {
  const open = useOpenFeedURL();
  return (
    <button
      type="button"
      title={url}
      onClick={(e) => {
        e.stopPropagation();
        open.mutate({ url });
      }}
      aria-busy={open.isPending}
      className="cursor-pointer font-medium decoration-1 underline-offset-[3px] hover:underline aria-busy:opacity-70"
      style={{ color }}
    >
      {label}
    </button>
  );
}

/** The hover card: who this is, at a glance. */
export function FeedCard({ id }: { id: number }) {
  const card = useQuery(cardQuery(id));
  const { follow, unfollow } = useFollow();
  const reader = useReader();
  if (!card.data) {
    return (
      <div className="flex h-24 items-center justify-center">
        <Spinner />
      </div>
    );
  }
  const { feed, latest } = card.data;
  const following = feed.sub === "follow";
  return (
    <div className="flex flex-col gap-3">
      <div className="flex items-start gap-3">
        <Avatar feed={feed} size={48} />
        <div className="min-w-0 flex-1">
          {/* The button shares the nick's line alone, so the address has the card's width. Its domain is there, not beside the nick. */}
          <div className="flex min-h-8 items-center gap-3">
            <Author feed={{ ...feed, handle: "" }} card={false} className="flex-1 overflow-x-clip" />
            {feed.sub !== "own" && !reader && (
              <Button
                size="sm"
                variant={following ? "outline" : "primary"}
                onClick={() => (following ? unfollow.mutate(feed) : follow.mutate({ url: feed.url, nick: feed.nick }))}
              >
                {following ? "Following" : "Follow"}
              </Button>
            )}
          </div>
          <div className="truncate text-small text-faint" title={feed.url}>
            {address(feed)}
          </div>
          {feed.ownNick && <div className="mt-0.5 truncate text-small text-muted">Calls themselves {feed.ownNick}</div>}
        </div>
      </div>
      {feed.description && <p className="text-small text-muted">{feed.description}</p>}
      <div className="flex gap-4 text-small text-muted">
        <span>
          <b className="font-semibold text-fg tabular-nums">{feed.twts}</b> twts
        </span>
        <span>
          <b className="font-semibold text-fg tabular-nums">{feed.following}</b> following
        </span>
        <span>
          <b className="font-semibold text-fg tabular-nums">{feed.followers}</b> followers
        </span>
        {feed.followsYou && <span className="ml-auto text-faint">follows you</span>}
      </div>
      {latest && <p className="line-clamp-2 border-l-2 border-line-strong pl-3 text-small text-muted">{latest.snippet}</p>}
    </div>
  );
}
