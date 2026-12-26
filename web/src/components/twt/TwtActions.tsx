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
  ZoomIn,
} from "lucide-react";
import { useRef } from "react";
import { toast } from "sonner";
import { useFollow, useMute, useTwtState } from "@/api/actions";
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
  return t.feed.local ? `${location.origin}/~${t.feed.ownNick ?? t.feed.nick}/${t.hash}` : `${location.origin}/t/${t.hash}`;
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

/**
 * Reply, bookmark, its link and the rest of what can be done with a twt.
 * onView, for a reply in a conversation's tree, shows it at full width.
 */
export function TwtActions({ twt, onView, className }: { twt: Twt; onView?: () => void; className?: string }) {
  return useReader() ? (
    <ReaderActions twt={twt} className={className} />
  ) : (
    <MemberActions twt={twt} onView={onView} className={className} />
  );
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

function MemberActions({ twt, onView, className }: { twt: Twt; onView?: () => void; className?: string }) {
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
      <TwtMenu twt={twt} onView={onView} />
    </div>
  );
}

/** Whether you may edit or delete a twt: it's yours, and not in an archive, where twts stay as they are. */
export const canChange = ({ state }: Twt) => state.own && !state.archived;

/** What a twt's menu and the keys f, N, m and d do: the author's for others' twts, deleting for yours. */
export function useTwtCommands() {
  const { setDeleting, setRenaming } = useUI();
  const mute = useMute();
  const { follow, unfollow } = useFollow();
  return {
    toggleFollow: ({ feed, state }: Twt) => {
      if (state.own) return;
      if (feed.sub === "follow") unfollow.mutate(feed);
      else follow.mutate({ url: feed.url, nick: feed.nick });
    },
    rename: ({ feed, state }: Twt) => {
      if (state.own) return;
      if (feed.sub === "follow") setRenaming(feed);
      else toast("Only feeds you follow have a name of your own");
    },
    toggleMute: ({ feed, state }: Twt) => !state.own && mute.mutate({ feed, on: !feed.muted }),
    askDelete: (t: Twt) => canChange(t) && setDeleting(t),
  };
}

export function TwtMenu({ twt, onView }: { twt: Twt; onView?: () => void }) {
  const ui = useUI();
  const { markRead } = useTwtState();
  const { toggleFollow, rename, toggleMute, askDelete } = useTwtCommands();
  const muteThread = useMuteThread();
  const own = twt.state.own;
  const following = twt.feed.sub === "follow";
  const viewing = useRef(false);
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
      <MenuContent
        // Viewing a twt moves the focus to it, where the keys go on working.
        onCloseAutoFocus={(e) => {
          if (viewing.current) e.preventDefault();
          viewing.current = false;
        }}
      >
        {onView && (
          <MenuItem
            icon={<ZoomIn />}
            keys="z"
            onSelect={() => {
              viewing.current = true;
              onView();
            }}
          >
            View twt by {twt.feed.nick}
          </MenuItem>
        )}
        <MenuItem icon={<GitBranch />} keys="R" onSelect={() => ui.openCompose({ kind: "reply", twt, branch: true })}>
          Branch off a sub-thread
        </MenuItem>
        {canChange(twt) && (
          <>
            <MenuItem icon={<Pencil />} keys="e" onSelect={() => ui.openCompose({ kind: "edit", twt })}>
              Edit
            </MenuItem>
            <MenuItem icon={<Trash2 />} keys="d" danger onSelect={() => askDelete(twt)}>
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
            <MenuItem icon={following ? <UserMinus /> : <UserPlus />} keys="f" onSelect={() => toggleFollow(twt)}>
              {following ? "Unfollow" : "Follow"} {twt.feed.nick}
            </MenuItem>
            {following && (
              <MenuItem icon={<Pencil />} keys="N" onSelect={() => rename(twt)}>
                Rename {twt.feed.nick}
              </MenuItem>
            )}
            <MenuItem icon={twt.feed.muted ? <Volume2 /> : <VolumeX />} keys="m" onSelect={() => toggleMute(twt)}>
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
