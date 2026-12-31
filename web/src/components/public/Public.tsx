import { useInfiniteQuery, useQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { Check, Copy, Link2 } from "lucide-react";
import { type ReactNode, useState } from "react";
import { publicTwtQuery, publicTwtsQuery, publicUserQuery } from "@/api/public";
import { sessionQuery } from "@/api/queries";
import type { Feed, Twt } from "@/api/types.gen";
import { fullTime } from "@/lib/time";
import { writtenBody } from "@/lib/written";
import { Wordmark } from "../layout/NavRail";
import { Avatar } from "../twt/Avatar";
import { Embeds } from "../twt/Embeds";
import { useInk } from "../twt/ink";
import { RichText } from "../twt/RichText";
import { TimeAgo } from "../twt/TimeAgo";
import { Button, Spinner } from "../ui/primitives";

/**
 * The pod's public pages, for anyone with a link: a person's profile and
 * their twts, read-only, in the app's one column. Signing in leads back
 * to the same page, inside the app.
 */
export function PublicFrame({ children }: { children: ReactNode }) {
  const pod = useQuery(sessionQuery()).data?.pod;
  const here = typeof location === "undefined" ? "/" : location.pathname;
  return (
    <div className="min-h-dvh bg-canvas [--gutter:1rem] sm:[--gutter:1.5rem]">
      <header className="sticky top-0 z-10 border-b border-line bg-canvas/90 backdrop-blur">
        <div className="mx-auto flex h-14 max-w-[640px] items-center gap-3 px-(--gutter)">
          <Wordmark />
          {pod?.name && pod.name !== "twtxter" && <span className="truncate font-mono text-meta text-faint">{pod.name}</span>}
          <Link to="/login" search={{ next: here }} className="ml-auto">
            <Button size="sm" variant="outline" tabIndex={-1}>
              Sign in
            </Button>
          </Link>
        </div>
      </header>
      <main id="content" className="mx-auto min-h-[calc(100dvh-3.5rem)] max-w-[640px] border-line sm:border-x">
        {children}
      </main>
    </div>
  );
}

/** A twt, read-only: no actions, its author's page a click away. */
function PublicTwt({ twt, big }: { twt: Twt; big?: boolean }) {
  const ink = useInk(twt.feed.colorSeed, twt.feed.url);
  const author = (
    <a href={`/~${twt.feed.nick}`} className="font-semibold hover:underline decoration-1 underline-offset-[3px]" style={{ color: ink }}>
      {twt.feed.nick}
    </a>
  );
  return (
    <article className="flex gap-3.5 px-(--gutter) py-4">
      <a href={`/~${twt.feed.nick}`} aria-label={`${twt.feed.nick}'s page`} tabIndex={-1} className="shrink-0">
        <Avatar feed={twt.feed} size={big ? 48 : 42} className="mt-0.5" />
      </a>
      <div className="min-w-0 flex-1">
        <header className="flex items-baseline gap-2">
          {author}
          <span className="truncate text-faint">{twt.feed.handle}</span>
          {!big && (
            <a href={`/~${twt.feed.nick}/${twt.hash}`} className="ml-auto pl-2 hover:underline">
              <TimeAgo ms={twt.createdAt} raw={twt.tsRaw} />
            </a>
          )}
        </header>
        <RichText
          blocks={writtenBody(twt)}
          className={big ? "twt-text mt-1.5 text-[1.125rem] leading-relaxed text-fg" : "twt-text mt-1 text-twt text-fg"}
        />
        <Embeds embeds={twt.embeds} />
        {big && (
          <p className="mt-4 flex flex-wrap gap-x-3 font-mono text-meta text-faint">
            <time dateTime={new Date(twt.createdAt).toISOString()}>{fullTime(twt.createdAt)}</time>
            {twt.replyCount > 0 && <span>{twt.replyCount === 1 ? "1 reply" : `${twt.replyCount} replies`}</span>}
            <span className="truncate">#{twt.hash}</span>
          </p>
        )}
      </div>
    </article>
  );
}

/** Where to follow a feed from: its address, for any twtxt client. */
function FollowBox({ feed }: { feed: Feed }) {
  const [copied, setCopied] = useState(false);
  return (
    <section className="border-b border-line px-(--gutter) py-4">
      <p className="text-small text-muted">Follow {feed.nick} in any twtxt client with this address:</p>
      <div className="mt-2 flex items-center gap-2">
        <code className="min-w-0 flex-1 truncate rounded-[8px] bg-surface px-3 py-2 font-mono text-small text-fg">{feed.url}</code>
        <Button
          size="sm"
          variant="quiet"
          aria-label="Copy the feed address"
          onClick={() =>
            navigator.clipboard?.writeText(feed.url).then(() => {
              setCopied(true);
              setTimeout(() => setCopied(false), 1500);
            })
          }
        >
          {copied ? <Check className="size-4" /> : <Copy className="size-4" />}
        </Button>
      </div>
    </section>
  );
}

function Missing({ what }: { what: string }) {
  return (
    <div className="px-(--gutter) py-16 text-center">
      <h1 className="text-title font-semibold text-fg">{what}</h1>
      <p className="mt-2 text-muted">The address may be wrong, or what was here was removed.</p>
    </div>
  );
}

function Loading() {
  return (
    <div className="flex justify-center py-16">
      <Spinner />
    </div>
  );
}

/** /~nick: a person's profile and twts. */
export function PublicProfile({ nick }: { nick: string }) {
  const user = useQuery(publicUserQuery(nick));
  const twts = useInfiniteQuery(publicTwtsQuery(nick));
  if (user.isPending) return <Loading />;
  const f = user.data;
  if (!f) return <Missing what="Nobody here goes by that name" />;
  const items = twts.data?.pages.flatMap((p) => p.items) ?? [];
  return (
    <>
      <ProfileHeader feed={f} />
      <FollowBox feed={f} />
      {twts.isPending ? (
        <Loading />
      ) : items.length === 0 ? (
        <p className="px-(--gutter) py-12 text-center text-muted">{f.nick} hasn't posted yet.</p>
      ) : (
        <div className="divide-y divide-line">
          {items.map((t) => (
            <PublicTwt key={t.hash} twt={t} />
          ))}
        </div>
      )}
      {twts.hasNextPage && (
        <div className="flex justify-center border-t border-line py-4">
          <Button variant="outline" size="sm" onClick={() => twts.fetchNextPage()} disabled={twts.isFetchingNextPage}>
            Show older twts
          </Button>
        </div>
      )}
    </>
  );
}

function ProfileHeader({ feed: f }: { feed: Feed }) {
  const ink = useInk(f.colorSeed, f.url);
  return (
    <section className="border-b border-line px-(--gutter) pt-6 pb-5">
      <div className="flex items-start gap-5">
        <Avatar feed={f} size={88} />
        <div className="min-w-0 flex-1 pt-1">
          <h1 className="truncate text-display leading-tight font-semibold tracking-[-0.02em]" style={{ color: ink }}>
            {f.nick}
          </h1>
          <p className="mt-1 truncate font-mono text-small text-muted" title={f.url}>
            {f.url.replace(/^https?:\/\//, "")}
          </p>
        </div>
      </div>
      {f.description && <p className="mt-4 text-read leading-relaxed text-fg">{f.description}</p>}
      {(f.links?.length ?? 0) > 0 && (
        <ul className="mt-3 flex flex-wrap gap-x-5 gap-y-1.5">
          {f.links?.map((l) => (
            <li key={l.url}>
              <a
                href={l.url}
                target="_blank"
                rel="me noopener noreferrer nofollow ugc"
                className="flex items-center gap-1.5 text-small text-link underline-offset-4 hover:underline"
              >
                <Link2 className="size-3.5" strokeWidth={2} />
                {l.title || l.url.replace(/^https?:\/\//, "")}
              </a>
            </li>
          ))}
        </ul>
      )}
      <dl className="mt-4 flex gap-6 text-small">
        {(
          [
            [f.twts, "twts"],
            [f.following, "following"],
            [f.followers, "followers"],
          ] as const
        ).map(([n, label]) => (
          <div key={label} className="flex gap-1.5">
            <dt className="sr-only">{label}</dt>
            <dd className="font-semibold tabular-nums text-fg">{n.toLocaleString()}</dd>
            <span className="text-muted" aria-hidden>
              {label}
            </span>
          </div>
        ))}
      </dl>
    </section>
  );
}

/** /~nick/<hash>: one twt, and where its author can be followed. */
export function PublicTwtPage({ nick, hash }: { nick: string; hash: string }) {
  const twt = useQuery(publicTwtQuery(hash));
  const user = useQuery(publicUserQuery(nick));
  if (twt.isPending) return <Loading />;
  const t = twt.data;
  if (!t || t.feed.nick !== nick) return <Missing what="No such twt here" />;
  return (
    <>
      <div className="border-b border-line">
        <PublicTwt twt={t} big />
      </div>
      {(t.subject || t.replyCount > 0) && (
        <p className="border-b border-line px-(--gutter) py-3 text-small text-muted">
          It's part of a conversation.{" "}
          <Link to="/login" search={{ next: `/t/${t.hash}` }} className="text-link underline-offset-4 hover:underline">
            Sign in
          </Link>{" "}
          to read it all.
        </p>
      )}
      {user.data && <FollowBox feed={user.data} />}
      <p className="px-(--gutter) py-4">
        <a href={`/~${nick}`} className="text-small text-link underline-offset-4 hover:underline">
          More from {nick}
        </a>
      </p>
    </>
  );
}
