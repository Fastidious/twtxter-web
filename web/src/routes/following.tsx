import { useQuery, useQueryClient } from "@tanstack/react-query";
import { createFileRoute, Link } from "@tanstack/react-router";
import { ArrowDownUp, BookOpen, Ellipsis, ExternalLink, Pencil, UserMinus, UserPlus, Volume2, VolumeX } from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import { useFollow, useMute } from "@/api/actions";
import { api } from "@/api/client";
import { followersQuery, followingQuery } from "@/api/queries";
import { useOpenFeedURL } from "@/api/reading";
import type { Follower, FollowItem } from "@/api/types.gen";
import { FollowByAddress } from "@/components/layout/FollowByAddress";
import { Empty, PageHeader } from "@/components/layout/PageHeader";
import { Author } from "@/components/twt/Author";
import { Avatar } from "@/components/twt/Avatar";
import { TimeAgo } from "@/components/twt/TimeAgo";
import {
  Button,
  Dialog,
  IconButton,
  Menu,
  MenuContent,
  MenuItem,
  MenuRadio,
  MenuSeparator,
  MenuTrigger,
  Segmented,
  Spinner,
} from "@/components/ui/primitives";
import { useUI } from "@/lib/ui";

export const Route = createFileRoute("/following")({
  validateSearch: (s: Record<string, unknown>): { show?: "followers" } => ({ show: s.show === "followers" ? "followers" : undefined }),
  component: FollowPage,
});

const statusText: Record<string, string> = {
  error: "Last fetch failed",
  gone: "Gone: nothing is at its address any more",
  cert_changed: "Its Gemini certificate changed",
};

type Sort = "recent" | "unread" | "name";
const sorts: { value: Sort; label: string }[] = [
  { value: "recent", label: "Recent" },
  { value: "unread", label: "Unread" },
  { value: "name", label: "A to Z" },
];
const followerSorts = sorts.filter((o) => o.value !== "unread");

/** Whom you follow, and who follows you: two lists in one place. */
function FollowPage() {
  return Route.useSearch().show === "followers" ? <FollowerList /> : <Following />;
}

/** The order of a list. Narrow phones choose it from a menu, so the title keeps its room. */
function SortControl({ value, onChange, options }: { value: Sort; onChange: (v: Sort) => void; options: typeof sorts }) {
  return (
    <>
      <Segmented label="Sort" value={value} onChange={onChange} options={options} className="max-[479px]:hidden" />
      <Menu>
        <MenuTrigger asChild>
          <button
            type="button"
            aria-label={`Sort: ${options.find((o) => o.value === value)?.label}`}
            className="tap inline-flex size-8 shrink-0 items-center justify-center rounded-full text-faint transition-colors hover:bg-surface-2 hover:text-fg data-[state=open]:bg-surface-2 data-[state=open]:text-fg min-[480px]:hidden"
          >
            <ArrowDownUp className="size-[18px]" strokeWidth={1.75} />
          </button>
        </MenuTrigger>
        <MenuContent>
          <MenuRadio value={value} onChange={onChange} options={options} />
        </MenuContent>
      </Menu>
    </>
  );
}

/** Between the two lists, in the same place on both. */
function FollowTabs({ show }: { show: "following" | "followers" }) {
  const navigate = Route.useNavigate();
  const fresh = useQuery(followersQuery()).data?.items.filter((f) => f.new).length ?? 0;
  return (
    <div className="flex items-center border-b border-line px-(--gutter) py-2.5">
      <Segmented
        label="Show"
        keep="follows"
        value={show}
        onChange={(v) => navigate({ search: (prev) => ({ ...prev, show: v === "followers" ? v : undefined }), replace: true })}
        options={[
          { value: "following", label: "Following" },
          { value: "followers", label: fresh && show === "following" ? `Followers · ${fresh} new` : "Followers" },
        ]}
      />
    </div>
  );
}

function Following() {
  const list = useQuery(followingQuery());
  const [sort, setSort] = useState<Sort>("recent");
  const [adding, setAdding] = useState(false);
  const items = useMemo(() => {
    const all = [...(list.data ?? [])];
    if (sort === "name") all.sort((a, b) => a.feed.nick.localeCompare(b.feed.nick));
    else if (sort === "unread") all.sort((a, b) => b.unread - a.unread);
    else all.sort((a, b) => (b.lastTwtAt ?? 0) - (a.lastTwtAt ?? 0));
    return all;
  }, [list.data, sort]);
  return (
    <>
      <PageHeader title="Following" sub={list.data ? `${list.data.length} feeds` : undefined}>
        <SortControl value={sort} onChange={setSort} options={sorts} />
        <IconButton label="Follow a feed" onClick={() => setAdding(true)}>
          <UserPlus className="size-[18px]" strokeWidth={1.75} />
        </IconButton>
      </PageHeader>
      <FollowTabs show="following" />
      {list.isPending ? (
        <div className="flex justify-center py-16">
          <Spinner />
        </div>
      ) : !items.length ? (
        <div className="px-6 py-20">
          <Empty title="You don't follow anyone yet">
            <button type="button" onClick={() => setAdding(true)} className="font-medium text-accent">
              Follow a feed by its address
            </button>
            , or{" "}
            <Link to="/discover" className="font-medium text-accent">
              discover some
            </Link>
            .
          </Empty>
        </div>
      ) : (
        <ul className="divide-y divide-line pb-16">
          {items.map((f) => (
            <Row key={f.feed.url} item={f} />
          ))}
        </ul>
      )}
      <Dialog open={adding} onOpenChange={setAdding} title="Follow a feed" className="w-[min(520px,calc(100vw-24px))]">
        <div className="flex flex-col gap-4 p-6">
          <div>
            <h2 className="text-title font-semibold text-fg">Follow a feed</h2>
            <p className="mt-1 text-small text-muted">
              Its address: any twtxt.txt over https, Gemini or Gopher. Open it to read it before you follow.
            </p>
          </div>
          <FollowByAddress autoFocus onDone={() => setAdding(false)} />
          <div className="flex justify-end">
            <Button variant="quiet" onClick={() => setAdding(false)}>
              Cancel
            </Button>
          </div>
        </div>
      </Dialog>
    </>
  );
}

function Row({ item }: { item: FollowItem }) {
  const { unfollow } = useFollow();
  const mute = useMute();
  const { setRenaming } = useUI();
  const problem = item.status !== "ok" ? statusText[item.status] : undefined;
  return (
    <li className="flex items-center gap-3.5 px-(--gutter) py-3">
      <Avatar feed={item.feed} size={40} />
      <div className="min-w-0 flex-1">
        <Author feed={item.feed} />
        <p className="mt-0.5 flex items-center gap-3 text-small text-faint">
          {problem ? (
            <span className="text-warn">{problem}</span>
          ) : item.lastTwtAt ? (
            <span>
              Last twt <TimeAgo ms={item.lastTwtAt} phrase className="text-small" />
            </span>
          ) : (
            <span>No twts yet</span>
          )}
          {item.attention && <span className="text-accent">{item.attention}</span>}
        </p>
      </div>
      {item.unread > 0 && (
        <span className="font-mono text-meta text-unread tabular-nums" title={`${item.unread} unread`}>
          {item.unread}
        </span>
      )}
      <Menu>
        <MenuTrigger asChild>
          <button
            type="button"
            aria-label={`More for ${item.feed.nick}`}
            className="flex size-8 items-center justify-center rounded-full text-faint hover:bg-surface-2 hover:text-fg data-[state=open]:bg-surface-2"
          >
            <Ellipsis className="size-[17px]" strokeWidth={1.75} />
          </button>
        </MenuTrigger>
        <MenuContent>
          <MenuItem icon={<ExternalLink />} onSelect={() => window.open(item.feed.url, "_blank", "noopener")}>
            Open the twtxt.txt
          </MenuItem>
          <MenuItem icon={<Pencil />} onSelect={() => setRenaming(item.feed)}>
            Rename {item.feed.nick}
          </MenuItem>
          <MenuItem icon={<VolumeX />} onSelect={() => mute.mutate({ feed: item.feed, on: true })}>
            Mute {item.feed.nick}
          </MenuItem>
          <MenuSeparator />
          <MenuItem icon={<UserMinus />} danger onSelect={() => unfollow.mutate(item.feed)}>
            Unfollow {item.feed.nick}
          </MenuItem>
        </MenuContent>
      </Menu>
    </li>
  );
}

/** "14 · 3 unconfirmed": as the feed's count has them, then the others. */
function howMany(items: Follower[], hidden: number) {
  const confirmed = items.filter((f) => f.confirmed).length + hidden;
  const others = items.length + hidden - confirmed;
  return others ? `${confirmed} · ${others} unconfirmed` : `${confirmed}`;
}

/**
 * Who follows you. The new ones keep their mark for as long as the list
 * stays open; the pod is told they've been seen at once.
 */
function FollowerList() {
  const qc = useQueryClient();
  const list = useQuery(followersQuery());
  const [sort, setSort] = useState<Sort>("recent");
  const [fresh, setFresh] = useState<ReadonlySet<string>>(new Set());
  const unseen = list.data?.items.filter((f) => f.new).map((f) => f.feed.url);
  const key = unseen?.join(" ");
  useEffect(() => {
    if (!key) return;
    setFresh((had) => new Set([...had, ...key.split(" ")]));
    api("/api/followers/seen", { method: "POST" }).then(
      () => qc.invalidateQueries({ queryKey: ["followers"] }),
      () => {}, // still new next time
    );
  }, [key, qc]);
  const items = useMemo(() => {
    const all = [...(list.data?.items ?? [])];
    const isNew = (f: Follower) => Number(!!f.new || fresh.has(f.feed.url));
    if (sort === "name") all.sort((a, b) => a.feed.nick.localeCompare(b.feed.nick));
    else all.sort((a, b) => isNew(b) - isNew(a)); // else as the pod has them, the latest first
    return all;
  }, [list.data, sort, fresh]);
  const hidden = list.data?.private ?? 0;
  return (
    <>
      <PageHeader title="Followers" sub={list.data ? howMany(list.data.items, hidden) : undefined}>
        <SortControl value={sort} onChange={setSort} options={followerSorts} />
      </PageHeader>
      <FollowTabs show="followers" />
      {list.isPending ? (
        <div className="flex justify-center py-16">
          <Spinner />
        </div>
      ) : !items.length && !hidden ? (
        <div className="px-6 py-20">
          <Empty title="No followers yet">
            They show up here when their feed lists yours, or when their client says who it reads your feed for.
          </Empty>
        </div>
      ) : (
        <div className="pb-16">
          <ul className="divide-y divide-line">
            {items.map((f) => (
              <FollowerRow key={f.feed.url} item={f} fresh={!!f.new || fresh.has(f.feed.url)} />
            ))}
          </ul>
          {(hidden > 0 || items.some((f) => !f.confirmed)) && (
            <div className="flex flex-col gap-2 border-t border-line px-(--gutter) py-4 text-small text-faint">
              {hidden > 0 && (
                <p>
                  {items.length ? "And " : ""}
                  {hidden === 1
                    ? "1 person here who keeps their follows private."
                    : `${hidden} people here who keep their follows private.`}
                </p>
              )}
              {items.some((f) => !f.confirmed) && (
                <p>
                  Unconfirmed followers say they follow you when they fetch your feed, but their own feed doesn't list yours. They aren't in
                  your follower count.
                </p>
              )}
            </div>
          )}
        </div>
      )}
    </>
  );
}

function FollowerRow({ item, fresh }: { item: Follower; fresh: boolean }) {
  const { follow } = useFollow();
  const mute = useMute();
  const open = useOpenFeedURL();
  const f = item.feed;
  return (
    <li className="flex items-center gap-3.5 px-(--gutter) py-3">
      <Avatar feed={f} size={40} />
      <div className="min-w-0 flex-1">
        <div className="flex items-baseline gap-2">
          {/* Beside a button a long nick gives way too, once the handle has. */}
          <Author
            feed={f}
            className="[&>:first-child]:min-w-0 [&>:first-child]:shrink [&>:first-child]:truncate [&>:nth-child(2)]:shrink-[9999]"
          />
          {fresh && <span className="shrink-0 font-mono text-meta text-unread">new</span>}
        </div>
        <p className="mt-0.5 text-small text-faint">
          {!item.confirmed ? (
            "Unconfirmed"
          ) : item.since ? (
            <>
              Followed you <TimeAgo ms={item.since} phrase className="text-small" />
            </>
          ) : (
            "Follows you"
          )}
        </p>
      </div>
      {f.sub === "follow" ? (
        <span className="shrink-0 text-small text-faint">Following</span>
      ) : (
        <Button size="sm" variant="outline" disabled={follow.isPending} onClick={() => follow.mutate({ url: f.url, nick: f.nick })}>
          Follow
        </Button>
      )}
      <Menu>
        <MenuTrigger asChild>
          <button
            type="button"
            aria-label={`More for ${f.nick}`}
            className="flex size-8 shrink-0 items-center justify-center rounded-full text-faint hover:bg-surface-2 hover:text-fg data-[state=open]:bg-surface-2"
          >
            <Ellipsis className="size-[17px]" strokeWidth={1.75} />
          </button>
        </MenuTrigger>
        <MenuContent>
          {!f.id && (
            <MenuItem icon={<BookOpen />} onSelect={() => open.mutate({ url: f.url })}>
              Read their feed here
            </MenuItem>
          )}
          <MenuItem icon={<ExternalLink />} onSelect={() => window.open(f.url, "_blank", "noopener")}>
            Open the twtxt.txt
          </MenuItem>
          {f.id > 0 && (
            <MenuItem icon={f.muted ? <Volume2 /> : <VolumeX />} onSelect={() => mute.mutate({ feed: f, on: !f.muted })}>
              {f.muted ? "Unmute" : "Mute"} {f.nick}
            </MenuItem>
          )}
        </MenuContent>
      </Menu>
    </li>
  );
}
