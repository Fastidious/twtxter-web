import { useQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { AtSign, Copy, Ellipsis, FileText, Link2, Pencil, TriangleAlert, Volume2, VolumeX } from "lucide-react";
import { type ReactNode, useState } from "react";
import { useFollow, useMute } from "@/api/actions";
import { feedQuery, sessionQuery } from "@/api/queries";
import type { Feed } from "@/api/types.gen";
import { CertReview } from "@/components/admin/CertReview";
import { CheckNow } from "@/components/admin/CheckNow";
import { Empty, MarkReadButton, PageHeader } from "@/components/layout/PageHeader";
import { Avatar } from "@/components/twt/Avatar";
import { useInk } from "@/components/twt/ink";
import { copy } from "@/components/twt/TwtActions";
import { FeedTwtList } from "@/components/twt/TwtList";
import { Button, Menu, MenuContent, MenuItem, MenuSeparator, MenuTrigger, Segmented, Spinner } from "@/components/ui/primitives";
import { address } from "@/lib/address";
import { useReader } from "@/lib/reader";
import { useUI } from "@/lib/ui";

const problems: Record<string, string> = {
  error: "The last fetch of this feed failed. Its twts below may be out of date.",
  gone: "This feed is gone: its server says it isn't there. No new twts will arrive.",
  cert_changed: "This Gemini feed presented a new certificate. Fetching is paused until an admin reviews it.",
};

/**
 * A feed's page: who, their twts and archive. A reader sees the
 * pages of the people here, at /~nick, without what a member can do.
 */
export function FeedPage({ id }: { id: number }) {
  const feed = useQuery(feedQuery(id));
  const admin = !!useQuery(sessionQuery()).data?.user?.isAdmin;
  const reader = useReader();
  const [tab, setTab] = useState<"twts" | "archive">("twts");
  if (feed.isPending) {
    return (
      <div className="flex justify-center py-24">
        <Spinner />
      </div>
    );
  }
  if (!feed.data) {
    return (
      <div className="px-6 py-24">
        <Empty title="This feed isn't known here">It may have been unfollowed by everyone on the pod.</Empty>
      </div>
    );
  }
  const f = feed.data;
  return (
    <>
      <PageHeader title={f.nick} back>
        {!reader && <MarkReadButton view="feed" feedId={id} />}
      </PageHeader>
      <Header feed={f} />
      {f.cert && admin ? (
        <CertReview review={f.cert} />
      ) : (
        problems[f.status] && (
          <p className="flex items-start gap-2.5 border-b border-line bg-[color-mix(in_oklab,var(--tx-warn)_8%,transparent)] px-(--gutter) py-3 text-small text-fg">
            <TriangleAlert className="mt-0.5 size-4 shrink-0 text-warn" strokeWidth={2} />
            <span className="min-w-0 flex-1">
              {problems[f.status]}
              {f.error && <span className="mt-0.5 block font-mono text-meta text-faint">{f.error}</span>}
            </span>
            {admin && f.status !== "cert_changed" && <CheckNow id={f.id} className="-mr-1.5" />}
          </p>
        )
      )}
      <div className="flex items-center border-b border-line px-(--gutter) py-2.5">
        <Segmented
          label="Show"
          value={tab}
          onChange={setTab}
          options={[
            { value: "twts", label: "Twts" },
            { value: "archive", label: "Archive", disabled: !f.hasArchive },
          ]}
        />
      </div>
      <FeedTwtList
        key={tab}
        id={id}
        archive={tab === "archive"}
        empty={<Empty title={tab === "archive" ? "The archive is empty" : `${f.nick} hasn't posted yet`} />}
      />
    </>
  );
}

function Header({ feed: f }: { feed: Feed }) {
  const ink = useInk(f.colorSeed, f.url);
  const { follow, unfollow } = useFollow();
  const mute = useMute();
  const reader = useReader();
  const following = f.sub === "follow";
  const { openCompose, setRenaming } = useUI();
  return (
    <section className="relative border-b border-line px-(--gutter) pt-6 pb-5">
      <div className="flex items-start gap-5">
        <Avatar feed={f} size={88} />
        <div className="min-w-0 flex-1 pt-1">
          <h2 className="truncate text-display leading-tight font-semibold tracking-[-0.02em]" style={{ color: ink }}>
            {f.nick}
          </h2>
          {f.ownNick && <p className="mt-1 truncate text-small text-muted">Calls themselves {f.ownNick}</p>}
          <p className="mt-1 truncate text-small text-muted" title={f.url}>
            {address(f)}
          </p>
          <div className="mt-3 flex flex-wrap items-center gap-2">
            {f.sub !== "own" && !reader && (
              <Button
                variant={following ? "outline" : "primary"}
                size="sm"
                onClick={() => (following ? unfollow.mutate(f) : follow.mutate({ url: f.url, nick: f.nick }))}
              >
                {following ? "Following" : "Follow"}
              </Button>
            )}
            {f.followsYou && (
              <span className="inline-flex h-8 items-center rounded-full bg-surface-2 px-3 text-meta text-muted">Follows you</span>
            )}
            {f.muted && <span className="inline-flex h-8 items-center rounded-full bg-surface-2 px-3 text-meta text-muted">Muted</span>}
            {f.local && (
              <span className="inline-flex h-8 items-center rounded-full bg-accent-soft px-3 text-meta font-medium text-accent">
                On this pod
              </span>
            )}
            <Menu>
              <MenuTrigger asChild>
                <button
                  type="button"
                  aria-label="More"
                  className="flex size-8 items-center justify-center rounded-full border border-line text-muted hover:bg-surface-2 hover:text-fg"
                >
                  <Ellipsis className="size-4" strokeWidth={1.75} />
                </button>
              </MenuTrigger>
              <MenuContent align="start">
                <MenuItem icon={<Copy />} onSelect={() => copy(f.url, "feed address")}>
                  Copy the feed address
                </MenuItem>
                <MenuItem icon={<FileText />} onSelect={() => window.open(f.url, "_blank", "noopener")}>
                  Open the twtxt.txt
                </MenuItem>
                {f.sub !== "own" && !reader && (
                  <>
                    <MenuSeparator />
                    <MenuItem icon={<AtSign />} onSelect={() => openCompose({ kind: "new", mention: f })}>
                      Mention {f.nick}
                    </MenuItem>
                    {following && (
                      <MenuItem icon={<Pencil />} onSelect={() => setRenaming(f)}>
                        Rename {f.nick}
                      </MenuItem>
                    )}
                    <MenuItem icon={f.muted ? <Volume2 /> : <VolumeX />} onSelect={() => mute.mutate({ feed: f, on: !f.muted })}>
                      {f.muted ? "Unmute" : "Mute"} {f.nick}
                    </MenuItem>
                  </>
                )}
              </MenuContent>
            </Menu>
          </div>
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
                rel={`${f.local ? "me " : ""}noopener noreferrer nofollow ugc`}
                className="flex items-center gap-1.5 text-small text-link hover:underline underline-offset-4"
              >
                <Link2 className="size-3.5" strokeWidth={2} />
                {l.title || l.url.replace(/^https?:\/\//, "")}
              </a>
            </li>
          ))}
        </ul>
      )}
      <dl className="mt-4 flex gap-6 text-small">
        <Stat n={f.twts} label="twts" />
        <Stat n={f.following} label="following" />
        <Stat n={f.followers} label="followers" link={f.sub === "own" && !reader ? followersLink : undefined} />
      </dl>
    </section>
  );
}

/** Your own followers are a list, for you alone. */
const followersLink = (children: ReactNode) => (
  <Link
    to="/following"
    search={{ show: "followers" }}
    className="tap flex items-baseline gap-1.5 decoration-1 underline-offset-[3px] hover:underline"
  >
    {children}
  </Link>
);

function Stat({ n, label, link }: { n: number; label: string; link?: (children: ReactNode) => ReactNode }) {
  const number = <span className="font-semibold text-fg tabular-nums">{n.toLocaleString()}</span>;
  if (link) {
    return (
      <div>
        <dt className="sr-only">{label}</dt>
        <dd>
          {link(
            <>
              {number} <span className="text-muted">{label}</span>
            </>,
          )}
        </dd>
      </div>
    );
  }
  return (
    <div className="flex items-baseline gap-1.5">
      <dt className="sr-only">{label}</dt>
      <dd>{number}</dd>
      <span className="text-muted" aria-hidden>
        {label}
      </span>
    </div>
  );
}
