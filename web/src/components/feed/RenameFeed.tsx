import { type FormEvent, useId, useState } from "react";
import { useRename } from "@/api/actions";
import { ApiError } from "@/api/client";
import type { FeedRef } from "@/api/types.gen";
import { useUI } from "@/lib/ui";
import { Button, Dialog } from "../ui/primitives";

/** Gives a feed you follow a name of your own, from a menu or with N, as in twtxter. */
export function RenameDialog() {
  const { renaming: feed, setRenaming } = useUI();
  const close = () => setRenaming(null);
  return (
    <Dialog
      open={!!feed}
      onOpenChange={(o) => !o && close()}
      title={`Rename ${feed?.nick ?? ""}`}
      className="w-[min(440px,calc(100vw-24px))]"
    >
      {feed && <Form feed={feed} onClose={close} />}
    </Dialog>
  );
}

function Form({ feed, onClose }: { feed: FeedRef; onClose: () => void }) {
  const rename = useRename();
  const [nick, setNick] = useState(feed.nick);
  const id = useId();
  const own = feed.ownNick ?? feed.nick;
  const refused = rename.error instanceof ApiError ? rename.error : undefined;
  const error = refused && (refused.problem.fields?.nick ?? refused.message);
  const save = (e: FormEvent) => {
    e.preventDefault();
    if (nick.trim() === feed.nick) return onClose();
    rename.mutate({ feed, nick }, { onSuccess: onClose });
  };
  return (
    <form onSubmit={save} className="flex flex-col gap-4 p-6">
      <div>
        <h2 className="text-title font-semibold break-words text-fg">Rename {feed.nick}</h2>
        <p className="mt-1 text-small text-muted">
          Your name for them, here and in twtxter. Others can see it too: in your mentions of them, and in your feed's list of follows if
          you share it.
        </p>
      </div>
      <div>
        <input
          value={nick}
          onChange={(e) => setNick(e.target.value)}
          onFocus={(e) => e.target.select()}
          placeholder={own}
          aria-label="Name"
          aria-describedby={id}
          aria-invalid={!!error}
          maxLength={64}
          autoCapitalize="none"
          autoCorrect="off"
          autoComplete="off"
          spellCheck={false}
          autoFocus
          className="h-10 w-full rounded-[8px] border border-line-strong bg-surface px-3 text-small text-fg outline-none placeholder:text-faint focus:border-accent/70 aria-invalid:border-error pointer-coarse:text-read"
        />
        <p id={id} className={error ? "mt-2 text-small text-error" : "mt-2 text-small text-faint"}>
          {error || `Leave it empty for the name they use, ${own}.`}
        </p>
      </div>
      <div className="flex justify-end gap-2">
        <Button variant="quiet" onClick={onClose}>
          Cancel
        </Button>
        <Button variant="primary" type="submit" disabled={rename.isPending}>
          Rename
        </Button>
      </div>
    </form>
  );
}
