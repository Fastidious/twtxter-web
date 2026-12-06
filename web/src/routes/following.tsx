import { useQuery } from "@tanstack/react-query";
import { createFileRoute, Link } from "@tanstack/react-router";
import { ArrowDownUp, Ellipsis, ExternalLink, UserMinus, UserPlus, VolumeX } from "lucide-react";
import { useMemo, useState } from "react";
import { useFollow, useMute } from "@/api/actions";
import { followingQuery } from "@/api/queries";
import type { FollowItem } from "@/api/types.gen";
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

export const Route = createFileRoute("/following")({ component: Following });

const statusText: Record<string, string> = {
  error: "Last fetch failed",
  gone: "Gone: nothing is at its address any more",
  cert_changed: "Its Gemini certificate changed",
};

const sorts = [
  { value: "recent", label: "Recent" },
  { value: "unread", label: "Unread" },
  { value: "name", label: "A to Z" },
] as const;

function Following() {
  const list = useQuery(followingQuery());
  const [sort, setSort] = useState<(typeof sorts)[number]["value"]>("recent");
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
        {/* Narrow phones choose the order from a menu, so the title keeps its room. */}
        <Segmented label="Sort" value={sort} onChange={setSort} options={sorts} className="max-[479px]:hidden" />
        <Menu>
          <MenuTrigger asChild>
            <button
              type="button"
              aria-label={`Sort: ${sorts.find((o) => o.value === sort)?.label}`}
              className="tap inline-flex size-8 shrink-0 items-center justify-center rounded-[6px] text-faint transition-colors hover:bg-surface-2 hover:text-fg data-[state=open]:bg-surface-2 data-[state=open]:text-fg min-[480px]:hidden"
            >
              <ArrowDownUp className="size-[18px]" strokeWidth={1.75} />
            </button>
          </MenuTrigger>
          <MenuContent>
            <MenuRadio value={sort} onChange={setSort} options={sorts} />
          </MenuContent>
        </Menu>
        <IconButton label="Follow a feed" onClick={() => setAdding(true)}>
          <UserPlus className="size-[18px]" strokeWidth={1.75} />
        </IconButton>
      </PageHeader>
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
            className="flex size-8 items-center justify-center rounded-[6px] text-faint hover:bg-surface-2 hover:text-fg data-[state=open]:bg-surface-2"
          >
            <Ellipsis className="size-[17px]" strokeWidth={1.75} />
          </button>
        </MenuTrigger>
        <MenuContent>
          <MenuItem icon={<ExternalLink />} onSelect={() => window.open(item.feed.url, "_blank", "noopener")}>
            Open the twtxt.txt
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
