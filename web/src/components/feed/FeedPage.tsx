import { useQuery } from "@tanstack/react-query";
import { Archive, Copy, Ellipsis, FileText, Link2, TriangleAlert, VolumeX } from "lucide-react";
import { useState } from "react";
import { useFollow, useMute } from "@/api/actions";
import { feedQuery, rawFeedQuery, sessionQuery } from "@/api/queries";
import type { Feed } from "@/api/types.gen";
import { CertReview } from "@/components/admin/CertReview";
import { Empty, PageHeader } from "@/components/layout/PageHeader";
import { Avatar } from "@/components/twt/Avatar";
import { useInk } from "@/components/twt/ink";
import { copy } from "@/components/twt/TwtActions";
import { FeedTwtList } from "@/components/twt/TwtList";
import { Button, Menu, MenuContent, MenuItem, MenuSeparator, MenuTrigger, Segmented, Spinner } from "@/components/ui/primitives";
import { useReader } from "@/lib/reader";

const problems: Record<string, string> = {
  error: "The last fetch of this feed failed. Its twts below may be out of date.",
  gone: "This feed is gone: its server answers 410. No new twts will arrive.",
  cert_changed: "This Gemini feed presented a new certificate. Fetching is paused until an admin reviews it.",
};

/**
 * A feed's page: who, their twts, archive and file. A reader sees the
 * pages of the people here, at /~nick, without what a member can do.
 */
export function FeedPage({ id }: { id: number }) {
  const feed = useQuery(feedQuery(id));
  const admin = !!useQuery(sessionQuery()).data?.user?.isAdmin;
  const [tab, setTab] = useState<"twts" | "archive" | "raw">("twts");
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
      <PageHeader title={f.nick} sub={`${f.twts} twts`} back />
      <Header feed={f} />
      {f.cert && admin ? (
        <CertReview review={f.cert} />
      ) : (
        problems[f.status] && (
          <p className="flex items-start gap-2.5 border-b border-line bg-[color-mix(in_oklab,var(--tx-warn)_8%,transparent)] px-(--gutter) py-3 text-small text-fg">
            <TriangleAlert className="mt-0.5 size-4 shrink-0 text-warn" strokeWidth={2} />
            <span>
              {problems[f.status]}
              {f.error && <span className="mt-0.5 block font-mono text-meta text-faint">{f.error}</span>}
            </span>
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
            ...(f.hasArchive ? [{ value: "archive" as const, label: "Archive" }] : []),
            { value: "raw", label: "twtxt.txt" },
          ]}
        />
      </div>
      {tab === "raw" ? (
        <RawFeed id={id} />
      ) : (
        <FeedTwtList
          key={tab}
          id={id}
          archive={tab === "archive"}
          empty={<Empty title={tab === "archive" ? "The archive is empty" : `${f.nick} hasn't posted yet`} />}
        />
      )}
    </>
  );
}

function Header({ feed: f }: { feed: Feed }) {
  const ink = useInk(f.colorSeed, f.url);
  const { follow, unfollow } = useFollow();
  const mute = useMute();
  const reader = useReader();
  const following = f.sub === "follow";
  return (
    <section className="relative border-b border-line px-(--gutter) pt-6 pb-5">
      <div className="flex items-start gap-5">
        <Avatar feed={f} size={88} />
        <div className="min-w-0 flex-1 pt-1">
          <h2 className="truncate text-display leading-tight font-semibold tracking-[-0.02em]" style={{ color: ink }}>
            {f.nick}
          </h2>
          <p className="mt-1 truncate font-mono text-small text-muted" title={f.url}>
            {f.url.replace(/^https?:\/\//, "")}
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
            {f.followsYou && <span className="rounded-[6px] bg-surface-2 px-2 py-1 text-meta text-muted">Follows you</span>}
            {f.local && <span className="rounded-[6px] bg-accent-soft px-2 py-1 text-meta font-medium text-accent">On this pod</span>}
            <Menu>
              <MenuTrigger asChild>
                <button
                  type="button"
                  aria-label="More"
                  className="flex size-8 items-center justify-center rounded-[6px] border border-line text-muted hover:bg-surface-2 hover:text-fg"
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
                    <MenuItem icon={<VolumeX />} onSelect={() => mute.mutate({ feed: f, on: true })}>
                      Mute {f.nick}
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
                rel="noopener noreferrer nofollow ugc"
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
        <Stat n={f.followers} label="followers" />
        {f.hasArchive && (
          <span className="ml-auto flex items-center gap-1.5 text-faint">
            <Archive className="size-3.5" strokeWidth={1.75} /> has an archive
          </span>
        )}
      </dl>
    </section>
  );
}

function Stat({ n, label }: { n: number; label: string }) {
  return (
    <div className="flex items-baseline gap-1.5">
      <dt className="sr-only">{label}</dt>
      <dd className="font-semibold text-fg tabular-nums">{n.toLocaleString()}</dd>
      <span className="text-muted" aria-hidden>
        {label}
      </span>
    </div>
  );
}

/** The feed file itself, the way twtxt clients see it. */
function RawFeed({ id }: { id: number }) {
  const raw = useQuery(rawFeedQuery(id));
  if (raw.isPending) {
    return (
      <div className="flex justify-center py-16">
        <Spinner />
      </div>
    );
  }
  const lines = (raw.data ?? "").split("\n");
  return (
    <pre className="overflow-x-auto px-(--gutter) py-4 font-mono text-[12.5px] leading-[1.7] text-fg">
      {lines.map((line, i) => (
        // biome-ignore lint/suspicious/noArrayIndexKey: lines of a file
        <div key={i} className={line.startsWith("#") ? "text-faint" : undefined}>
          {line.startsWith("#") ? (
            line
          ) : line.includes("\t") ? (
            <>
              <span className="text-accent">{line.slice(0, line.indexOf("\t"))}</span>
              <span className="text-faint">{"  "}</span>
              {line.slice(line.indexOf("\t") + 1).replaceAll("\u2028", " ␤ ")}
            </>
          ) : (
            line || " "
          )}
        </div>
      ))}
    </pre>
  );
}
