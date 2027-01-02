import { Link } from "@tanstack/react-router";
import { Check, ChevronLeft, ChevronRight, Copy } from "lucide-react";
import { type CSSProperties, type ReactNode, useEffect, useRef, useState } from "react";
import { type Block, type Inline, StyleBold, StyleItalic, StyleStrike } from "@/api/types.gen";
import { cn } from "@/lib/cn";
import { useReader } from "@/lib/reader";
import { Picture, Unavailable, useBroken } from "../ui/Picture";
import { Dialog, IconButton } from "../ui/primitives";
import { Mention } from "./Author";
import { copy } from "./TwtActions";

/**
 * A twt's rich text, rendered from the server's block tree into elements.
 * Never HTML strings: every link is an <a> we build, with a scheme the
 * server already allowed. Code blocks get a copy button, but not in a
 * preview cut to a few lines (copyCode false), which would copy what it
 * doesn't show.
 */
export function RichText({ blocks, className, copyCode = true }: { blocks: Block[]; className?: string; copyCode?: boolean }) {
  return <div className={cn("twt-text", className)}>{blocks.map((b, i) => renderBlock(b, i, copyCode))}</div>;
}

function renderBlock(b: Block, key: number, copyCode: boolean): ReactNode {
  switch (b.t) {
    case "p": {
      const images = b.c.filter((i): i is Img => i.t === "img");
      const text = withoutImages(b.c);
      return (
        <div key={key}>
          {text.length > 0 && <p>{renderInlines(text)}</p>}
          {images.length > 0 && <Images images={images} />}
        </div>
      );
    }
    case "quote":
      return <blockquote key={key}>{b.b.map((x, i) => renderBlock(x, i, copyCode))}</blockquote>;
    case "ul":
      return (
        <ul key={key}>
          {b.items.map((it, i) => (
            // biome-ignore lint/suspicious/noArrayIndexKey: list items have no identity
            <li key={i}>{renderInlines(it)}</li>
          ))}
        </ul>
      );
    case "code":
      return <CodeBlock key={key} text={b.text} copyable={copyCode} />;
  }
}

// Browsers only hand out the clipboard over https or on localhost.
const canCopy = typeof navigator !== "undefined" && !!navigator.clipboard;

/**
 * A fenced code block. Its copy button has the box's top-right corner to
 * itself, beside the part that scrolls sideways. It copies the text as the
 * pod sent it: as written, without the fence's language tag.
 */
function CodeBlock({ text, copyable }: { text: string; copyable: boolean }) {
  const [copied, setCopied] = useState(false);
  useEffect(() => {
    if (!copied) return;
    const t = setTimeout(() => setCopied(false), 1500);
    return () => clearTimeout(t);
  }, [copied]);
  // Scrolls sideways: the keyboard can reach it, to scroll it with the
  // arrows. Not in a preview, which opens the whole twt.
  const box = useRef<HTMLPreElement>(null);
  const [scrolls, setScrolls] = useState(false);
  // biome-ignore lint/correctness/useExhaustiveDependencies: another text may be wider in the same box
  useEffect(() => {
    const el = box.current;
    if (!el || !copyable) return;
    const sizes = new ResizeObserver(() => setScrolls(el.scrollWidth > el.clientWidth));
    sizes.observe(el);
    return () => sizes.disconnect();
  }, [copyable, text]);
  const code = (
    <pre
      ref={box}
      {...(copyable && scrolls && { tabIndex: 0, role: "group", "aria-label": "Code" })}
      // They scroll the code here; a conversation's own keys would unfold.
      onKeyDown={(e) => (e.key === "ArrowLeft" || e.key === "ArrowRight") && e.stopPropagation()}
    >
      <code>{text}</code>
    </pre>
  );
  if (!copyable || !canCopy) return code;
  return (
    <div className="code-copy">
      {code}
      <IconButton
        label="Copy code"
        // The row behind opens its conversation on a click, and the
        // window's keys would act on Enter or Space.
        onClick={(e) => {
          e.stopPropagation();
          copy(text, "code").then((ok) => ok && setCopied(true));
        }}
        onKeyDown={(e) => e.stopPropagation()}
        className="m-1 select-none hover:bg-fg/10"
      >
        {copied ? <Check className="size-[15px]" strokeWidth={2} /> : <Copy className="size-[15px]" strokeWidth={1.75} />}
      </IconButton>
    </div>
  );
}

const blank = (i: Inline | undefined) => i?.t === "br" || (i?.t === "text" && !i.v.trim());

/**
 * A paragraph's words without its images, which show below it: a line that
 * held only an image leaves no empty line behind, and none is left at
 * either end.
 */
function withoutImages(c: Inline[]): Inline[] {
  const out: Inline[] = [];
  for (const i of c) {
    if (i.t === "img") continue;
    if (i.t === "br") {
      while (out.length && blank(out[out.length - 1]) && out[out.length - 1]?.t !== "br") out.pop();
      if (!out.length || out[out.length - 1]?.t === "br") continue;
    }
    out.push(i);
  }
  while (out.length && blank(out[out.length - 1])) out.pop();
  return out;
}

function renderInlines(c: Inline[]): ReactNode[] {
  return c.map((i, k) => renderInline(i, k));
}

function styled(v: string, s: number | undefined, key: number): ReactNode {
  let node: ReactNode = v;
  if (!s) return v;
  if (s & StyleStrike) node = <s>{node}</s>;
  if (s & StyleItalic) node = <em>{node}</em>;
  if (s & StyleBold) node = <strong className="font-semibold">{node}</strong>;
  return <span key={key}>{node}</span>;
}

/** Long naked URLs: the host and the start of the path. */
function display(text: string, href: string): string {
  if (text !== href) return text;
  const bare = href.replace(/^(https?):\/\//, "");
  return bare.length > 44 ? `${bare.slice(0, 42)}…` : bare;
}

/** A #tag: a search for it, or for a reader (who can't search) the tag. */
function Tag({ v }: { v: string }) {
  if (useReader()) return <span className="text-link">#{v}</span>;
  return (
    <Link
      to="/search"
      search={{ q: `#${v}` }}
      onClick={(e) => e.stopPropagation()}
      className="text-link decoration-1 underline-offset-[3px] hover:underline"
    >
      #{v}
    </Link>
  );
}

function renderInline(i: Inline, key: number): ReactNode {
  switch (i.t) {
    case "text":
      return styled(i.v, i.s, key);
    case "br":
      return <br key={key} />;
    case "mention":
      return <Mention key={key} {...i} />;
    case "tag":
      return <Tag key={key} v={i.v} />;
    case "link":
      return (
        <a
          key={key}
          href={i.href}
          target="_blank"
          rel="noopener noreferrer nofollow ugc"
          title={i.href}
          onClick={(e) => e.stopPropagation()}
          className="twt-link"
        >
          {styled(display(i.text, i.href), i.s, key)}
        </a>
      );
    case "code":
      return <code key={key}>{i.v}</code>;
    case "img":
      return null;
  }
}

type Img = Extract<Inline, { t: "img" }>;

/** The tallest a lone image stands in a list. */
const ONE_MAX_HEIGHT = 420;

/**
 * A lone image whose size the pod knows keeps its own shape, up to
 * ONE_MAX_HEIGHT tall, and holds that space before it loads. Without a
 * size it fills a fixed box instead, cropped, so the list never moves.
 */
function oneImage(img: Img): CSSProperties | undefined {
  if (!img.width || !img.height) return undefined;
  return { aspectRatio: `${img.width} / ${img.height}`, width: `min(100%, ${Math.round((ONE_MAX_HEIGHT * img.width) / img.height)}px)` };
}

/** The most tiles a gallery shows; the last of them counts the rest. */
const MAX_TILES = 4;

function Images({ images }: { images: Img[] }) {
  const [open, setOpen] = useState<number | null>(null);
  const n = images.length;
  const tiles = images.slice(0, MAX_TILES);
  const t = tiles.length;
  const more = n - t;
  // Two to four share a box of fixed shape, each filling its cell; three
  // put the first one tall on the left. More than four show four, the
  // last with how many more the viewer holds.
  return (
    <div className={cn("mt-2.5 grid gap-1.5", t === 2 && "aspect-[2/1] grid-cols-2", t > 2 && "aspect-[3/2] grid-cols-2 grid-rows-2")}>
      {tiles.map((img, i) => (
        <Tile
          // biome-ignore lint/suspicious/noArrayIndexKey: a twt may show the same image twice
          key={`${i}:${img.src}`}
          img={img}
          i={i}
          n={n}
          more={more > 0 && i === t - 1 ? more : 0}
          tall={t === 3 && i === 0}
          onOpen={() => setOpen(i)}
        />
      ))}
      <Viewer images={images} index={open} onIndex={setOpen} />
    </div>
  );
}

/**
 * One image of a gallery, or the gallery's only one. An image that fails
 * to load leaves a placeholder in its cell, and still opens the viewer,
 * which links to the original.
 */
function Tile({ img, i, n, more, tall, onOpen }: { img: Img; i: number; n: number; more: number; tall: boolean; onOpen: () => void }) {
  const [broken, fail] = useBroken(img.src);
  const which = n > 1 ? `Image ${i + 1} of ${n}` : "Image";
  return (
    <button
      type="button"
      style={n === 1 ? oneImage(img) : undefined}
      // Named by the image's alt when it has one.
      aria-label={
        more ? `${img.alt || which}, and ${more} more` : img.alt ? undefined : broken ? `${which}, unavailable` : `${which}, not described`
      }
      onClick={(e) => {
        e.stopPropagation();
        onOpen();
      }}
      className={cn(
        "group/img relative block min-h-0 overflow-hidden rounded-card border border-line-card bg-surface-2 bg-clip-padding text-left",
        tall && "row-span-2",
        n === 1 && !(img.width && img.height) && "aspect-[16/10] w-full",
      )}
    >
      {broken ? (
        <Unavailable alt={img.alt} className="absolute inset-0" />
      ) : (
        <img
          src={img.src}
          alt={img.alt}
          width={img.width}
          height={img.height}
          loading="lazy"
          decoding="async"
          onError={fail}
          className="absolute inset-0 h-full w-full object-cover transition-transform duration-500 group-hover/img:scale-[1.015]"
        />
      )}
      {more ? (
        <span aria-hidden className="absolute inset-0 grid place-items-center bg-black/55 font-mono text-[22px] text-white">
          +{more}
        </span>
      ) : (
        img.alt && (
          <span className="absolute bottom-2 left-2 rounded-mark bg-black/60 px-1.5 py-0.5 font-mono text-[11px] text-white/85 opacity-0 transition-opacity group-hover/img:opacity-100">
            alt
          </span>
        )
      )}
    </button>
  );
}

/** How far a swipe goes before it turns the image. */
const SWIPE_PX = 40;

/**
 * A gallery's images one at a time, large. With more than one, arrows, the
 * arrow keys and a swipe step through them, and the frame keeps one shape
 * whatever each image's, so stepping doesn't resize the dialog.
 */
function Viewer({ images, index, onIndex }: { images: Img[]; index: number | null; onIndex: (i: number | null) => void }) {
  const n = images.length;
  const img = index === null ? undefined : images[index];
  const step = (d: number) => index !== null && onIndex((index + d + n) % n);
  const stepRef = useRef(step);
  stepRef.current = step;
  const many = n > 1;
  const showing = index !== null;
  useEffect(() => {
    if (!showing || !many) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "ArrowLeft" && e.key !== "ArrowRight") return;
      e.preventDefault();
      stepRef.current(e.key === "ArrowLeft" ? -1 : 1);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [showing, many]);
  const swipeFrom = useRef<number | null>(null);
  return (
    <Dialog
      open={showing}
      onOpenChange={(o) => !o && onIndex(null)}
      title={img?.alt || (many && index !== null ? `Image ${index + 1} of ${n}` : "Image")}
      className="top-[6vh] w-[min(1100px,calc(100vw-32px))] overflow-hidden bg-canvas p-0"
    >
      {img && index !== null && (
        <figure>
          <div
            className="relative bg-black"
            onPointerDown={(e) => {
              swipeFrom.current = many ? e.clientX : null;
            }}
            onPointerCancel={() => {
              swipeFrom.current = null;
            }}
            onPointerUp={(e) => {
              const from = swipeFrom.current;
              swipeFrom.current = null;
              if (from !== null && Math.abs(e.clientX - from) > SWIPE_PX) step(e.clientX < from ? 1 : -1);
            }}
          >
            <Picture
              key={img.src}
              src={img.src}
              alt={img.alt}
              draggable={false}
              className={cn("max-h-[78vh] w-full object-contain", many && "aspect-[4/3] touch-pan-y touch-pinch-zoom")}
              fallback={<Unavailable alt={img.alt} className={cn("aspect-[4/3] max-h-[78vh] w-full", many && "touch-pan-y")} />}
            />
            {many && (
              <>
                <StepButton label="Previous image" side="left" onClick={() => step(-1)} />
                <StepButton label="Next image" side="right" onClick={() => step(1)} />
              </>
            )}
          </div>
          <figcaption className="flex items-baseline gap-4 px-4 py-3 text-small text-muted">
            {many && (
              <span className="shrink-0 font-mono text-meta text-faint tabular-nums">
                {index + 1} / {n}
              </span>
            )}
            <span className="min-w-0 flex-1">{img.alt || img.title}</span>
            <a href={img.orig} target="_blank" rel="noopener noreferrer" className="shrink-0 font-mono text-meta text-faint hover:text-fg">
              original
            </a>
          </figcaption>
        </figure>
      )}
    </Dialog>
  );
}

function StepButton({ label, side, onClick }: { label: string; side: "left" | "right"; onClick: () => void }) {
  const Icon = side === "left" ? ChevronLeft : ChevronRight;
  return (
    <button
      type="button"
      aria-label={label}
      onClick={onClick}
      className={cn(
        "absolute top-1/2 grid size-11 -translate-y-1/2 place-items-center rounded-full bg-black/55 text-white/90 transition-colors hover:bg-black/75 hover:text-white",
        side === "left" ? "left-3" : "right-3",
      )}
    >
      <Icon size={22} strokeWidth={1.75} aria-hidden />
    </button>
  );
}
