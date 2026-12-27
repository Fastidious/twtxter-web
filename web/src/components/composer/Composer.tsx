import { useQuery } from "@tanstack/react-query";
import { Clock, GitBranch, ImagePlus, Reply, X } from "lucide-react";
import { type CSSProperties, type KeyboardEvent, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { toast } from "sonner";
import { useEditTwt, usePost } from "@/api/actions";
import { nicksQuery, replyPrefillQuery, sessionQuery } from "@/api/queries";
import type { FeedRef, Twt } from "@/api/types.gen";
import { IMAGE_TYPES, MaxImagesPerTwt } from "@/lib/attach";
import { lineAt } from "@/lib/caret";
import { cn } from "@/lib/cn";
import { editableText } from "@/lib/editable";
import { loadEmoji, type Match, searchEmoji } from "@/lib/emoji/search";
import { collapseMentions } from "@/lib/mentions";
import { usePrefs } from "@/lib/prefs";
import { type ComposeTarget, useFullScreenDialogs, useUI, useVisibleViewport, type VisibleViewport } from "@/lib/ui";
import { writtenBody } from "@/lib/written";
import { Author, Mention } from "../twt/Author";
import { Avatar } from "../twt/Avatar";
import { useInk } from "../twt/ink";
import { RichText } from "../twt/RichText";
import { Button, Dialog, IconButton, Kbd } from "../ui/primitives";
import { AttachmentList, imageFiles, useAttachments, useFileDrag } from "./Attachments";

/** The composer, in a dialog: new twts, replies (r), sub-threads (R) and edits. */
export function ComposerDialog() {
  const ui = useUI();
  const target = ui.compose;
  // On phones the composer is the whole screen, down to the keyboard's top.
  const view = useVisibleViewport(useFullScreenDialogs() && !!target);
  return (
    <Dialog
      open={!!target}
      onOpenChange={(o) => !o && ui.closeCompose()}
      title={target?.kind === "edit" ? "Edit twt" : target?.kind === "reply" ? "Reply" : "New twt"}
      className="top-[9vh] max-sm:top-0 max-sm:h-dvh max-sm:w-full max-sm:rounded-none max-sm:border-0"
      style={view ? { top: view.top, height: view.height } : undefined}
    >
      {target && <Composer key={key(target)} target={target} onDone={ui.closeCompose} view={view} />}
    </Dialog>
  );
}

// Drafts are kept by it, so a twt begun from someone's page leaves the one
// begun with n alone.
function key(t: ComposeTarget) {
  if (t.kind === "new") return t.mention ? `new:${t.mention.url}` : "new";
  return `${t.kind}:${t.twt.hash}:${t.kind === "reply" && t.branch ? "R" : "r"}`;
}

/** A hold in minutes, to the nearest half: "1 min", "2½ min", "½ min". */
function holdLabel(seconds: number) {
  const halves = Math.max(1, Math.round(seconds / 30));
  const whole = Math.floor(halves / 2);
  return `${whole || ""}${halves % 2 ? "½" : ""} min`;
}

/** Between the line being typed and its suggestions, and around both. */
const GAP = 6;
/** The room this many suggestions take, each 36px tall. */
const rows = (n: number) => n * 36 + 10;

type Suggest = { kind: "nick"; start: number; query: string } | { kind: "emoji"; start: number; query: string };

function Composer({ target, onDone, view }: { target: ComposeTarget; onDone: () => void; view: VisibleViewport | null }) {
  const me = useQuery(sessionQuery()).data?.user;
  const { settings } = usePrefs();
  const replyTo = target.kind === "reply" ? target.twt : undefined;
  const branch = target.kind === "reply" && target.branch;
  const prefill = useQuery({ ...replyPrefillQuery(replyTo?.hash ?? "", branch), enabled: !!replyTo });

  const draftKey = `twtxter.draft.${key(target)}`;
  const [editing] = useState(() => (target.kind === "edit" ? editableText(target.twt.raw) : undefined));
  // A reply starts with the mention that addresses it, as it will read: of
  // the answered twt's author, unless that's the viewer (twtxter's ReplyText).
  // So does a new twt that's to mention someone. In a reply that quotes, the
  // quote comes between the mention and the text, so the mention is above
  // the quote and the box starts empty, where a sentence starts.
  const [lead] = useState(() => {
    const to = target.kind === "new" ? target.mention : replyTo && !replyTo.state.own ? replyTo.feed : undefined;
    return to && collapseMentions(`@<${to.nick} ${to.url}> `);
  });
  // A draft nothing was written in yet is none: the composer starts over.
  const [draft] = useState(() => {
    const saved = sessionStorage.getItem(draftKey) ?? "";
    return saved.trim() && saved.trim() !== lead?.text.trim() ? saved : undefined;
  });
  // The pod quotes a twt mid-conversation, unless there's nothing in it to
  // quote; a sub-thread names the twt it answers (Prefill in internal/view).
  const quotable = !!replyTo?.parent && replyTo.parent !== replyTo.hash && !branch;
  const unquotedKey = `${draftKey}.unquoted`;
  const [keepQuote, setKeepQuote] = useState(() => quotable && !(draft && sessionStorage.getItem(unquotedKey)));
  const [text, setText] = useState(
    () => editing?.text ?? draft ?? (target.kind === "new" ? target.text : undefined) ?? (keepQuote ? undefined : lead?.text) ?? "",
  );
  const [picked, setPicked] = useState<Record<string, string>>(() => editing?.picked ?? lead?.picked ?? {});
  // Where the caret goes once the text is drawn: at the end to begin with.
  const caretTo = useRef<number | null>(text.length);
  // The space the composer put after a mention, the first one or one picked
  // from the suggestions: punctuation typed right after it takes its place,
  // so "@jdoe " and "," read "@jdoe,".
  const soft = useRef<number | null>(lead && text === lead.text ? text.length - 1 : null);
  const [suggest, setSuggest] = useState<Suggest | null>(null);
  // Escape closes the suggestions, not the composer. The dialog listens on
  // the document while capturing, so this listens on the window, before it.
  useEffect(() => {
    if (!suggest) return;
    const onKey = (e: globalThis.KeyboardEvent) => {
      if (e.key !== "Escape") return;
      e.stopPropagation();
      e.preventDefault();
      setSuggest(null);
    };
    window.addEventListener("keydown", onKey, true);
    return () => window.removeEventListener("keydown", onKey, true);
  }, [suggest]);
  const [active, setActive] = useState(0);
  const frame = useRef<HTMLDivElement>(null);
  const body = useRef<HTMLDivElement>(null);
  const area = useRef<HTMLTextAreaElement>(null);
  const post = usePost();
  const edit = useEditTwt();
  // Images can be pasted, dropped anywhere, or picked; not added in an edit.
  const canAttach = target.kind !== "edit";
  const att = useAttachments(canAttach ? draftKey : undefined);
  const picker = useRef<HTMLInputElement>(null);
  const dragging = useFileDrag((files) => canAttach && att.add(files));

  useEffect(() => {
    if (target.kind === "edit") return;
    sessionStorage.setItem(draftKey, text);
    if (quotable && !keepQuote) sessionStorage.setItem(unquotedKey, "1");
    else sessionStorage.removeItem(unquotedKey);
  }, [text, draftKey, target.kind, quotable, keepQuote, unquotedKey]);

  // biome-ignore lint/correctness/useExhaustiveDependencies: a new text is drawn
  useLayoutEffect(() => {
    const el = area.current;
    const pos = caretTo.current;
    if (!el || pos === null) return;
    caretTo.current = null;
    el.setSelectionRange(pos, pos);
  }, [text]);

  // The box is as tall as its text, so only the composer's body scrolls, not
  // the text inside it as well. The line being typed stays in sight, also
  // when the keyboard comes up.
  // biome-ignore lint/correctness/useExhaustiveDependencies: measures again whenever the text or the room for it changes
  useLayoutEffect(() => {
    const el = area.current;
    const pane = body.current;
    if (!el || !pane) return;
    const at = pane.scrollTop;
    el.style.flexGrow = "0";
    el.style.height = "0px";
    el.style.height = `${el.scrollHeight}px`;
    // Again where the body's scrollbar just took some of the width.
    if (el.scrollHeight > el.clientHeight) el.style.height = `${el.scrollHeight}px`;
    el.style.flexGrow = "";
    pane.scrollTop = at;
    if (document.activeElement !== el) return;
    const line = lineAt(el, el.selectionEnd);
    const seen = pane.getBoundingClientRect();
    if (line.bottom > seen.bottom - 2 * GAP) pane.scrollTop += line.bottom - seen.bottom + 2 * GAP;
    else if (line.top < seen.top + 2 * GAP) pane.scrollTop -= seen.top - line.top + 2 * GAP;
  }, [text, view?.height]);

  const nicks = useQuery({ ...nicksQuery(suggest?.kind === "nick" ? suggest.query : ""), enabled: suggest?.kind === "nick" });
  const [emoji, setEmoji] = useState<Match[]>([]);
  useEffect(() => {
    if (suggest?.kind !== "emoji") return setEmoji([]);
    let live = true;
    loadEmoji().then((all) => live && setEmoji(searchEmoji(all, suggest.query)));
    return () => {
      live = false;
    };
  }, [suggest]);
  const options: ({ kind: "nick"; feed: FeedRef } | { kind: "emoji"; match: Match })[] =
    suggest?.kind === "nick"
      ? (nicks.data ?? []).map((feed) => ({ kind: "nick" as const, feed }))
      : emoji.map((match) => ({ kind: "emoji" as const, match }));

  // The suggestions float by the line being typed: under it, or over it when
  // the keyboard or the window's end leaves less than four of them room. How
  // many there are doesn't matter, so they don't change sides as a name
  // narrows. Over it they cover the text, so no more than five and a half.
  const listed = !!suggest && options.length > 0;
  const from = suggest?.start ?? 0;
  const [spot, setSpot] = useState<CSSProperties>();
  // biome-ignore lint/correctness/useExhaustiveDependencies: the line moves with the text and the room for it
  useLayoutEffect(() => {
    const el = area.current;
    const pane = body.current;
    if (!listed || !el || !pane) return;
    const place = () => {
      const box = frame.current?.getBoundingClientRect();
      if (!box) return;
      const seen = pane.getBoundingClientRect();
      const inside = (y: number) => Math.min(Math.max(y, seen.top), seen.bottom);
      const line = lineAt(el, from);
      const top = inside(line.top);
      const bottom = inside(line.bottom);
      const vv = window.visualViewport;
      const end = vv ? vv.offsetTop + vv.height : window.innerHeight;
      const under = end - bottom - 2 * GAP;
      const over = top - seen.top - 2 * GAP;
      const column = el.getBoundingClientRect();
      setSpot({
        left: column.left - box.left,
        width: column.width,
        ...(under >= rows(4) || under >= over
          ? { top: bottom - box.top + GAP, maxHeight: under }
          : { bottom: box.bottom - top + GAP, maxHeight: Math.min(over, rows(5.5)) }),
      });
    };
    place();
    pane.addEventListener("scroll", place);
    window.addEventListener("resize", place);
    return () => {
      pane.removeEventListener("scroll", place);
      window.removeEventListener("resize", place);
    };
  }, [listed, from, text, view]);

  // The arrow keys can move past the ones in sight.
  // biome-ignore lint/correctness/useExhaustiveDependencies: a new query starts at the top
  useEffect(() => {
    if (listed) document.getElementById(`composer-option-${active}`)?.scrollIntoView({ block: "nearest" });
  }, [listed, active, suggest?.query]);

  const scan = (value: string, caret: number) => {
    const before = value.slice(0, caret);
    const at = /(^|[\s(])@([\w.-]*)$/.exec(before);
    if (at) return setSuggest({ kind: "nick", start: caret - (at[2]?.length ?? 0) - 1, query: at[2] ?? "" });
    const colon = /(^|\s):([a-z0-9_+-]{2,})$/i.exec(before);
    if (colon) return setSuggest({ kind: "emoji", start: caret - (colon[2]?.length ?? 0) - 1, query: colon[2] ?? "" });
    setSuggest(null);
  };
  // biome-ignore lint/correctness/useExhaustiveDependencies: a new query starts at the top
  useEffect(() => setActive(0), [suggest?.query, suggest?.kind]);

  const change = (value: string, caret: number) => {
    const at = soft.current;
    soft.current = null;
    if (at !== null && caret === at + 2) {
      const typed = value.slice(at + 1, at + 2);
      if (/[,.;:!?]/.test(typed) && value === text.slice(0, at + 1) + typed + text.slice(at + 1)) {
        value = value.slice(0, at) + value.slice(at + 1);
        caret = at + 1;
        caretTo.current = caret;
      }
    }
    setText(value);
    scan(value, caret);
  };

  const choose = (i: number) => {
    const o = options[i];
    const el = area.current;
    if (!o || !el || !suggest) return;
    const caret = el.selectionStart;
    // Whole when the pod wouldn't find the name in the text ("@<José url>").
    const mention = o.kind === "nick" ? collapseMentions(`@<${o.feed.nick} ${o.feed.url}> `) : undefined;
    const insert = o.kind === "nick" ? (mention?.text ?? "") : o.match.emoji.c;
    const next = text.slice(0, suggest.start) + insert + text.slice(caret);
    if (mention) setPicked((p) => ({ ...p, ...mention.picked }));
    soft.current = o.kind === "nick" ? suggest.start + insert.length - 1 : null;
    caretTo.current = suggest.start + insert.length;
    setText(next);
    setSuggest(null);
    el.focus();
  };

  // Without its quote a reply reads "@nick text", so the mention goes back
  // to the start of the box, and the caret stays where it was in the text.
  const unquote = () => {
    setKeepQuote(false);
    setSuggest(null);
    if (!lead) return;
    caretTo.current = lead.text.length + (area.current?.selectionStart ?? text.length);
    soft.current = lead.text.length - 1;
    setText(lead.text + text);
  };
  const noQuote = keepQuote && (prefill.isError || (prefill.isSuccess && !prefill.data.quote));
  // biome-ignore lint/correctness/useExhaustiveDependencies: once, when the pod has answered
  useLayoutEffect(() => {
    if (noQuote) unquote();
  }, [noQuote]);

  const quote = keepQuote ? prefill.data?.quote : undefined;
  // The mention above the quote, which the box doesn't hold.
  const above = keepQuote ? lead?.text.trimEnd() : undefined;
  const typed = useMemo(() => {
    const start = quote ? `${above ? `${above}, re:\n` : ""}${quote.trim()}\n\n` : above ? `${above} ` : "";
    return [...(start + text.trim())].length;
  }, [text, quote, above]);
  const length = typed + att.extraLength;
  const over = settings.softLimit > 0 && length > settings.softLimit;
  const busy = post.isPending || edit.isPending;
  // Just the mention it started with says nothing yet.
  const empty = (!text.trim() || text.trim() === lead?.text.trim()) && !att.items.length;
  const blocked = empty || busy || att.pending || att.failed;

  const send = () => {
    if (blocked) return;
    if (target.kind === "edit") {
      edit.mutate(
        { hash: target.twt.hash, text, picked, whole: true },
        {
          onSuccess: () => {
            toast("Saved");
            onDone();
          },
        },
      );
      return;
    }
    post.mutate(
      {
        // On a line of its own the mention goes before the quote by itself:
        // one the box starts with stays under it.
        text: above ? `${above}${quote ? "\n" : " "}${text}` : text,
        picked,
        replyTo: replyTo?.hash,
        branch,
        quote,
        // The text starts with its mentions: the pod adds only the subject.
        whole: replyTo ? true : undefined,
        images: att.images.length ? att.images : undefined,
      },
      {
        onSuccess: (t) => {
          sessionStorage.removeItem(draftKey);
          sessionStorage.removeItem(unquotedKey);
          att.forget();
          toast(t.state.held ? "Posted. It goes out when the hold ends." : "Posted");
          onDone();
        },
      },
    );
  };

  const onKey = (e: KeyboardEvent<HTMLTextAreaElement>) => {
    if (suggest && options.length) {
      if (e.key === "ArrowDown" || (e.key === "n" && e.ctrlKey)) {
        e.preventDefault();
        setActive((a) => (a + 1) % options.length);
        return;
      }
      if (e.key === "ArrowUp" || (e.key === "p" && e.ctrlKey)) {
        e.preventDefault();
        setActive((a) => (a - 1 + options.length) % options.length);
        return;
      }
      if (e.key === "Enter" || e.key === "Tab") {
        e.preventDefault();
        choose(active);
        return;
      }
      if (e.key === "Escape") {
        e.preventDefault();
        e.stopPropagation();
        setSuggest(null);
        return;
      }
    }
    if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) {
      e.preventDefault();
      send();
    }
  };

  const title = target.kind === "edit" ? "Edit your twt" : replyTo ? (branch ? "Start a sub-thread" : "Reply") : "What's on your mind?";
  const action = target.kind === "edit" ? "Save" : replyTo ? "Reply" : "Post";
  // Full screen on phones, where the action moves to the top bar.
  const phone = useFullScreenDialogs();

  return (
    <div ref={frame} className="relative flex max-h-[80vh] flex-col max-sm:h-full max-sm:max-h-none">
      {dragging && canAttach && (
        <div className="pointer-events-none absolute inset-2 z-20 grid place-items-center rounded-[12px] border-2 border-dashed border-accent bg-surface/90 text-small font-medium text-accent">
          {att.full ? `A twt can carry ${MaxImagesPerTwt} images` : "Drop images to attach them"}
        </div>
      )}
      {/* Phones: Close on the left and the action on the right, away from the screen's rounded bottom. */}
      <header className="flex h-12 shrink-0 items-center gap-2 border-b border-line pr-2 pl-4 max-sm:pl-1.5">
        {replyTo ? (
          branch ? (
            <GitBranch className="size-4 text-accent" strokeWidth={2} />
          ) : (
            <Reply className="size-4 text-accent" strokeWidth={2} />
          )
        ) : null}
        <h2 className="min-w-0 flex-1 truncate text-small font-semibold text-fg">{title}</h2>
        <Button
          size="sm"
          variant="quiet"
          onClick={onDone}
          aria-label="Close"
          className="px-2 max-sm:order-first max-sm:size-10 max-sm:px-0"
        >
          <X className="size-[18px] max-sm:size-5" strokeWidth={1.75} />
        </Button>
        {phone && (
          <Button variant="primary" size="md" onClick={send} disabled={blocked}>
            {action}
          </Button>
        )}
      </header>

      {/* On phones the text takes all the room there is, so a tap anywhere under it goes on writing. */}
      <div ref={body} className="flex min-h-0 flex-1 flex-col overflow-y-auto">
        {replyTo && <Parent twt={replyTo} branch={branch} />}
        <div className="flex shrink-0 grow gap-3 px-4 pt-4">
          {me && <Avatar feed={me.feed} size={40} />}
          <div className="flex min-w-0 flex-1 flex-col">
            {replyTo && keepQuote && (
              <QuoteChip
                to={lead && replyTo.feed}
                quote={quote}
                onDrop={() => {
                  unquote();
                  area.current?.focus();
                }}
              />
            )}
            <textarea
              ref={area}
              autoFocus
              value={text}
              rows={3}
              placeholder={replyTo ? `Reply to ${replyTo.feed.nick}` : "Write a twt"}
              onChange={(e) => change(e.target.value, e.target.selectionStart)}
              onSelect={(e) => scan(e.currentTarget.value, e.currentTarget.selectionStart)}
              onKeyDown={onKey}
              onPaste={(e) => {
                const files = canAttach ? imageFiles(e.clipboardData, { textWins: true }) : [];
                if (!files.length) return;
                e.preventDefault();
                att.add(files);
              }}
              onBlur={() => setTimeout(() => setSuggest(null), 120)}
              aria-autocomplete="list"
              aria-controls={listed ? "composer-suggest" : undefined}
              aria-activedescendant={listed ? `composer-option-${active}` : undefined}
              className={cn(
                "block min-h-[84px] w-full shrink-0 resize-none overflow-hidden bg-transparent pt-2 pb-3 text-lead leading-relaxed text-fg outline-none placeholder:text-faint",
                // Images stay right under the text.
                !att.items.length && "grow",
              )}
            />
            <AttachmentList items={att.items} onAlt={att.setAlt} onRemove={att.remove} onRetry={att.retry} onSend={send} />
          </div>
        </div>
      </div>

      <footer
        className={cn(
          "flex shrink-0 items-center gap-3 border-t border-line px-4 py-3",
          // Clear of the home indicator, unless the keyboard covers it.
          !view?.keyboard && "max-sm:pb-[max(12px,var(--safe-bottom))]",
        )}
      >
        {canAttach && (
          <>
            <input
              ref={picker}
              type="file"
              accept={IMAGE_TYPES.join(",")}
              multiple
              hidden
              onChange={(e) => {
                att.add([...(e.target.files ?? [])]);
                e.target.value = "";
              }}
            />
            <IconButton
              label={att.full ? `A twt can carry ${MaxImagesPerTwt} images` : "Add images"}
              aria-disabled={att.full}
              onClick={() => !att.full && picker.current?.click()}
              className={cn("-ml-1.5", att.full && "opacity-40 hover:bg-transparent hover:text-faint")}
            >
              <ImagePlus className="size-[18px]" strokeWidth={1.75} />
            </IconButton>
          </>
        )}
        {settings.holdSeconds > 0 && target.kind !== "edit" ? (
          <span className="flex min-w-0 items-center gap-1.5 text-small text-muted">
            <Clock className="size-3.5 shrink-0 text-accent" strokeWidth={2} />
            <span className="truncate">
              Held {holdLabel(settings.holdSeconds)}
              <span className="max-sm:hidden"> before it's published</span>
            </span>
          </span>
        ) : (
          <span className="hidden items-center gap-1.5 text-small text-faint sm:flex">
            <Kbd>@</Kbd> mention <Kbd>:</Kbd> emoji
          </span>
        )}
        <span
          title={att.items.length ? `Counts the ${att.extraLength} characters the images' links add` : undefined}
          className={cn("ml-auto font-mono text-meta tabular-nums", over ? "text-warn" : "text-faint")}
        >
          {empty ? null : settings.softLimit > 0 ? `${length}/${settings.softLimit}` : length}
        </span>
        {!phone && (
          <Button variant="primary" size="md" onClick={send} disabled={blocked} className="gap-2.5">
            {action}
            <span className="keyhint text-[16px] leading-none opacity-70">⌘↵</span>
          </Button>
        )}
      </footer>

      {listed && (
        <div
          id="composer-suggest"
          role="listbox"
          aria-label={suggest.kind === "nick" ? "People to mention" : "Emoji"}
          style={spot}
          className="absolute z-10 overflow-y-auto overscroll-contain rounded-[10px] border border-line-strong bg-surface p-1 shadow-pop"
        >
          {options.map((o, i) => (
            <div
              key={o.kind === "nick" ? o.feed.url : o.match.emoji.c}
              id={`composer-option-${i}`}
              role="option"
              tabIndex={-1}
              aria-selected={i === active}
              onMouseDown={(e) => {
                e.preventDefault();
                choose(i);
              }}
              onMouseEnter={() => setActive(i)}
              className={cn("flex h-9 cursor-pointer items-center gap-2.5 rounded-[7px] px-2 text-small", i === active && "bg-surface-2")}
            >
              {o.kind === "nick" ? (
                <>
                  <Avatar feed={o.feed} size={22} />
                  <Author feed={{ ...o.feed, ambiguous: true }} card={false} link={false} />
                </>
              ) : (
                <>
                  <span className="w-6 text-center text-lg leading-none">{o.match.emoji.c}</span>
                  <span className="font-mono text-meta text-muted">:{o.match.code}:</span>
                  <span className="truncate text-faint">{o.match.emoji.n}</span>
                </>
              )}
            </div>
          ))}
        </div>
      )}
    </div>
  );
}

/** The twt being answered, above the composer. */
function Parent({ twt, branch }: { twt: Twt; branch: boolean }) {
  const ink = useInk(twt.feed.colorSeed);
  return (
    <div className="relative flex shrink-0 gap-3 px-4 pt-4">
      <span
        aria-hidden
        className="absolute top-[60px] bottom-[-14px] left-[35px] w-[2px] rounded-full"
        style={{ background: `color-mix(in oklab, ${ink} 55%, transparent)` }}
      />
      <Avatar feed={twt.feed} size={40} />
      <div className="min-w-0 flex-1 pb-1">
        <Author feed={twt.feed} card={false} />
        <RichText blocks={writtenBody(twt)} copyCode={false} className="mt-0.5 line-clamp-4 text-small text-muted" />
        {branch && (
          <p className="mt-2 text-small text-faint">
            Your reply opens a sub-thread under this twt, instead of joining the main conversation.
          </p>
        )}
      </div>
    </div>
  );
}

/**
 * What a reply to a twt mid-conversation starts with, as it will read: whom
 * it answers, unless that's the viewer, and the "> " excerpt of their twt.
 */
function QuoteChip({ to, quote, onDrop }: { to?: FeedRef; quote?: string; onDrop: () => void }) {
  // One empty line until the pod has answered.
  const lines = (quote ?? "\u00a0")
    .split(/\u2028|\n/)
    .map((l) => l.replace(/^>\s?/, ""))
    .filter(Boolean);
  return (
    <figure className="mb-1 rounded-[8px] border border-line bg-surface-2/50 py-2 pr-2 pl-3">
      <figcaption className="flex items-center gap-2 text-meta text-faint">
        <span className="flex-1">
          Starts your reply<span className="max-sm:hidden">, so it reads on its own</span>
        </span>
        <button
          type="button"
          onClick={onDrop}
          className="rounded-[5px] px-1.5 py-0.5 font-medium text-muted hover:bg-surface hover:text-fg"
        >
          Remove quote
        </button>
      </figcaption>
      {to && (
        <p className="mt-1 text-small text-fg">
          <Mention nick={to.nick} />, re:
        </p>
      )}
      <blockquote className="mt-1 line-clamp-3 border-l-2 border-line-strong pl-2.5 text-small whitespace-pre-line text-muted">
        {lines.join("\n")}
      </blockquote>
    </figure>
  );
}
