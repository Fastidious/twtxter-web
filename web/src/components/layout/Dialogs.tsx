import { Copy } from "lucide-react";
import type { ReactNode } from "react";
import { useDeleteTwt } from "@/api/actions";
import { cn } from "@/lib/cn";
import { fullTime } from "@/lib/time";
import { useUI } from "@/lib/ui";
import { copy } from "../twt/TwtActions";
import { Button, Confirm, Dialog, Kbd } from "../ui/primitives";

const groups: { title: string; keys: [string, string][] }[] = [
  {
    title: "Moving around",
    keys: [
      ["j k", "Next and previous twt"],
      ["enter", "Open the conversation"],
      ["space", "Next unread"],
      ["esc", "Go back"],
      ["1 to 8", "Switch views"],
      ["/", "Search"],
      ["⌘K", "Commands"],
    ],
  },
  {
    title: "Twts",
    keys: [
      ["n", "New twt"],
      ["r", "Reply in the conversation"],
      ["R", "Reply in a sub-thread"],
      ["e", "Edit your twt"],
      ["d", "Delete your twt"],
      ["b", "Bookmark"],
      ["u", "Mark read or unread"],
      ["y", "Copy the link"],
      ["x", "View the raw line"],
      ["p", "Open the author's profile"],
      ["f", "Follow or unfollow the author"],
      ["N", "Rename the author, if you follow them"],
      ["m", "Mute or unmute the author"],
      ["A", "Mark the view read"],
      [".", "Show new twts"],
    ],
  },
  {
    title: "Conversations",
    keys: [
      ["t", "Tree or flat"],
      ["h l", "Fold and unfold replies"],
      ["z", "Zoom into a branch"],
      ["Z", "Zoom out"],
      ["g", "Group the timeline by conversation"],
    ],
  },
];

export function HelpDialog() {
  const ui = useUI();
  return (
    <Dialog open={ui.help} onOpenChange={ui.setHelp} title="Keyboard shortcuts" className="w-[min(760px,calc(100vw-24px))]">
      <div className="max-h-[76vh] overflow-y-auto p-6">
        <h2 className="mb-5 text-title font-semibold text-fg">Keyboard shortcuts</h2>
        <div className="grid gap-x-10 gap-y-6 sm:grid-cols-2">
          {groups.map((g) => (
            <section key={g.title} className={cn(g.title === "Twts" && "sm:row-span-2")}>
              <h3 className="mb-2 text-small font-semibold text-muted">{g.title}</h3>
              <dl className="flex flex-col">
                {g.keys.map(([k, what]) => (
                  <div key={k} className="flex items-center justify-between gap-4 border-b border-line py-1.5 last:border-0">
                    <dt className="text-small text-fg">{what}</dt>
                    <dd className="flex gap-1">
                      {k.split(" ").map((part) =>
                        part === "to" ? (
                          <span key={part} className="text-faint">
                            to
                          </span>
                        ) : (
                          <Kbd key={part}>{part}</Kbd>
                        ),
                      )}
                    </dd>
                  </div>
                ))}
              </dl>
            </section>
          ))}
        </div>
      </div>
    </Dialog>
  );
}

/** Before a twt of yours is deleted, by its menu or with d. */
export function DeleteDialog() {
  const { deleting: t, setDeleting } = useUI();
  const del = useDeleteTwt();
  const close = () => setDeleting(null);
  return (
    <Confirm
      open={!!t}
      onClose={close}
      title="Delete this twt from your feed?"
      action="Delete"
      pending={del.isPending}
      onConfirm={() => t && del.mutate(t, { onSettled: close })}
    >
      {t && (
        <>
          <span className="line-clamp-3 text-fg">{t.snippet}</span>
          {t.state.held ? (
            <span className="mt-2 block">It isn't published yet, so nobody will have seen it.</span>
          ) : (
            t.replyCount > 0 && (
              <span className="mt-2 block">
                {t.replyCount} {t.replyCount === 1 ? "reply loses its" : "replies lose their"} parent.
              </span>
            )
          )}
        </>
      )}
    </Confirm>
  );
}

/** The twt as it is in its feed: one line, tab-separated, U+2028 for new lines. */
export function RawDialog() {
  const ui = useUI();
  const t = ui.raw;
  return (
    <Dialog open={!!t} onOpenChange={(o) => !o && ui.setRaw(null)} title="The raw line" className="w-[min(720px,calc(100vw-24px))]">
      {t && (
        <div className="p-5">
          <h2 className="text-small font-semibold text-fg">The line in {t.feed.nick}'s feed</h2>
          <p className="mt-0.5 truncate font-mono text-meta text-faint">{t.feed.url}</p>
          <pre className="mt-4 overflow-x-auto rounded-[10px] border border-line bg-code-bg p-4 font-mono text-[13px] leading-relaxed whitespace-pre-wrap break-all text-fg">
            <span className="text-accent">{t.tsRaw}</span>
            <Mark>⇥</Mark>
            {renderRaw(t.raw)}
          </pre>
          <dl className="mt-4 grid grid-cols-[auto_1fr] gap-x-6 gap-y-1.5 text-small">
            <Row label="Hash">
              <span className="font-mono">#{t.hash}</span> <span className="text-faint">(v{t.hashVersion})</span>
            </Row>
            <Row label="Posted">{fullTime(t.createdAt)}</Row>
            {t.subject && (
              <Row label="Subject">
                <span className="font-mono">(#{t.subject.hash})</span>
              </Row>
            )}
          </dl>
          <div className="mt-5 flex justify-end gap-2">
            <Button variant="outline" size="sm" onClick={() => copy(`${t.tsRaw}\t${t.raw}`, "line")}>
              <Copy className="size-4" strokeWidth={1.75} /> Copy the line
            </Button>
          </div>
        </div>
      )}
    </Dialog>
  );
}

function renderRaw(raw: string): ReactNode[] {
  // biome-ignore lint/suspicious/noArrayIndexKey: the separators of one fixed string
  return raw.split("\u2028").flatMap((part, i) => (i === 0 ? [part] : [<Mark key={i}>␤</Mark>, part]));
}

function Mark({ children }: { children: ReactNode }) {
  return (
    <span className="mx-0.5 text-faint" title={children === "⇥" ? "Tab" : "U+2028, a line separator"}>
      {children}
    </span>
  );
}

function Row({ label, children }: { label: string; children: ReactNode }) {
  return (
    <>
      <dt className="text-faint">{label}</dt>
      <dd className="text-fg">{children}</dd>
    </>
  );
}
