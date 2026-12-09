import {
  BellOff,
  Bookmark,
  BookmarkCheck,
  Copy,
  Ellipsis,
  FileText,
  GitBranch,
  Link2,
  Mail,
  MailOpen,
  Pencil,
  Reply,
  Trash2,
  UserMinus,
  UserPlus,
  Volume2,
  VolumeX,
} from "lucide-react";
import { toast } from "sonner";
import { useDeleteTwt, useFollow, useMute, useTwtState } from "@/api/actions";
import { useMuteThread } from "@/api/reading";
import type { Twt } from "@/api/types.gen";
import { cn } from "@/lib/cn";
import { useReader } from "@/lib/reader";
import { useUI } from "@/lib/ui";
import { IconButton, Menu, MenuContent, MenuItem, MenuSeparator, MenuTrigger } from "../ui/primitives";

/**
 * A twt's link: for one by someone on the pod, its public page, which
 * anyone can open and chat apps unfurl; else its conversation here.
 */
export function permalink(t: Twt) {
  return t.feed.local ? `${location.origin}/~${t.feed.nick}/${t.hash}` : `${location.origin}/t/${t.hash}`;
}

/** Copies text and says so; resolves to whether it worked. */
export function copy(text: string, what: string): Promise<boolean> {
  return (
    navigator.clipboard?.writeText(text).then(
      () => {
        toast(`Copied ${what}`);
        return true;
      },
      () => {
        toast.error(`Couldn't copy the ${what}`);
        return false;
      },
    ) ?? Promise.resolve(false)
  );
}

/** Reply, bookmark, its link and the rest of what can be done with a twt. */
export function TwtActions({ twt, className }: { twt: Twt; className?: string }) {
  return useReader() ? <ReaderActions twt={twt} className={className} /> : <MemberActions twt={twt} className={className} />;
}

/**
 * A reader's: how many replies (the row opens them), and its link. The
 * same height as a member's, so rows read alike.
 */
function ReaderActions({ twt, className }: { twt: Twt; className?: string }) {
  return (
    <div
      className={cn("-ml-2 flex items-center gap-1", className)}
      onClick={(e) => e.stopPropagation()}
      onKeyDown={(e) => e.stopPropagation()}
    >
      {twt.replyCount > 0 && (
        <span className="inline-flex h-8 items-center gap-1.5 px-2 text-faint">
          <Reply className="size-[17px]" strokeWidth={1.75} aria-hidden />
          <span className="font-mono text-meta tabular-nums">{twt.replyCount}</span>
          <span className="sr-only">{twt.replyCount === 1 ? "reply" : "replies"}</span>
        </span>
      )}
      <IconButton label="Copy link" keys="y" onClick={() => copy(permalink(twt), "link")}>
        <Link2 className="size-[17px]" strokeWidth={1.75} />
      </IconButton>
    </div>
  );
}

function MemberActions({ twt, className }: { twt: Twt; className?: string }) {
  const ui = useUI();
  const { toggleBookmark } = useTwtState();
  return (
    <div
      className={cn("-ml-2 flex items-center gap-1", className)}
      onClick={(e) => e.stopPropagation()}
      onKeyDown={(e) => e.stopPropagation()}
    >
      <IconButton
        label="Reply"
        // The name includes the visible count, so "click 3" works by voice.
        aria-label={twt.replyCount > 0 ? `Reply, ${twt.replyCount} ${twt.replyCount === 1 ? "reply" : "replies"}` : "Reply"}
        keys="r"
        onClick={() => ui.openCompose({ kind: "reply", twt, branch: false })}
        className="w-auto gap-1.5 px-2"
      >
        <Reply className="size-[17px]" strokeWidth={1.75} />
        {twt.replyCount > 0 && <span className="font-mono text-meta tabular-nums">{twt.replyCount}</span>}
      </IconButton>
      <IconButton
        label={twt.state.bookmarked ? "Remove bookmark" : "Bookmark"}
        keys="b"
        active={twt.state.bookmarked}
        onClick={() => toggleBookmark(twt)}
      >
        {twt.state.bookmarked ? (
          <BookmarkCheck className="size-[17px]" strokeWidth={1.75} />
        ) : (
          <Bookmark className="size-[17px]" strokeWidth={1.75} />
        )}
      </IconButton>
      <IconButton label="Copy link" keys="y" onClick={() => copy(permalink(twt), "link")}>
        <Link2 className="size-[17px]" strokeWidth={1.75} />
      </IconButton>
      <TwtMenu twt={twt} />
    </div>
  );
}

export function TwtMenu({ twt }: { twt: Twt }) {
  const ui = useUI();
  const { markRead } = useTwtState();
  const del = useDeleteTwt();
  const mute = useMute();
  const muteThread = useMuteThread();
  const { follow, unfollow } = useFollow();
  const own = twt.state.own;
  const following = twt.feed.sub === "follow";
  return (
    <Menu>
      <MenuTrigger asChild>
        <button
          type="button"
          aria-label="More actions"
          className="inline-flex size-8 items-center justify-center rounded-[6px] text-faint transition-colors hover:bg-surface-2 hover:text-fg data-[state=open]:bg-surface-2 data-[state=open]:text-fg"
        >
          <Ellipsis className="size-[17px]" strokeWidth={1.75} />
        </button>
      </MenuTrigger>
      <MenuContent>
        <MenuItem icon={<GitBranch />} keys="R" onSelect={() => ui.openCompose({ kind: "reply", twt, branch: true })}>
          Branch off a sub-thread
        </MenuItem>
        {own && (
          <>
            <MenuItem icon={<Pencil />} keys="e" onSelect={() => ui.openCompose({ kind: "edit", twt })}>
              Edit
            </MenuItem>
            <MenuItem icon={<Trash2 />} keys="d" danger onSelect={() => del.mutate(twt)}>
              Delete from your feed
            </MenuItem>
          </>
        )}
        <MenuSeparator />
        <MenuItem icon={twt.state.read ? <Mail /> : <MailOpen />} keys="u" onSelect={() => markRead(twt, !twt.state.read)}>
          {twt.state.read ? "Mark as unread" : "Mark as read"}
        </MenuItem>
        <MenuItem icon={<Copy />} onSelect={() => copy(twt.hash, "hash")}>
          Copy hash <span className="font-mono text-meta text-faint">#{twt.hash}</span>
        </MenuItem>
        <MenuItem icon={<FileText />} keys="x" onSelect={() => ui.setRaw(twt)}>
          View the raw line
        </MenuItem>
        {!own && (
          <>
            <MenuSeparator />
            {following ? (
              <MenuItem icon={<UserMinus />} keys="f" onSelect={() => unfollow.mutate(twt.feed)}>
                Unfollow {twt.feed.nick}
              </MenuItem>
            ) : (
              <MenuItem icon={<UserPlus />} keys="f" onSelect={() => follow.mutate({ url: twt.feed.url, nick: twt.feed.nick })}>
                Follow {twt.feed.nick}
              </MenuItem>
            )}
            <MenuItem
              icon={twt.feed.muted ? <Volume2 /> : <VolumeX />}
              keys="m"
              onSelect={() => mute.mutate({ feed: twt.feed, on: !twt.feed.muted })}
            >
              {twt.feed.muted ? "Unmute" : "Mute"} {twt.feed.nick}
            </MenuItem>
          </>
        )}
        <MenuItem icon={<BellOff />} onSelect={() => muteThread.mutate({ hash: twt.hash, on: true })}>
          Mute this conversation
        </MenuItem>
      </MenuContent>
    </Menu>
  );
}
