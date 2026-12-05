import { Link } from "@tanstack/react-router";
import { type CSSProperties, type ReactNode, useState } from "react";
import { type Block, type Inline, StyleBold, StyleItalic, StyleStrike } from "@/api/types.gen";
import { cn } from "@/lib/cn";
import { Dialog } from "../ui/primitives";
import { Mention } from "./Author";

/**
 * A twt's rich text, rendered from the server's block tree into elements.
 * Never HTML strings: every link is an <a> we build, with a scheme the
 * server already allowed.
 */
export function RichText({ blocks, className }: { blocks: Block[]; className?: string }) {
  return <div className={cn("twt-text", className)}>{blocks.map((b, i) => renderBlock(b, i))}</div>;
}

function renderBlock(b: Block, key: number): ReactNode {
  switch (b.t) {
    case "p": {
      const images = b.c.filter((i) => i.t === "img");
      const text = b.c.filter((i) => i.t !== "img");
      const hasText = text.some((i) => i.t !== "br" && !(i.t === "text" && !i.v.trim()));
      return (
        <div key={key}>
          {hasText && <p>{renderInlines(trimBreaks(text))}</p>}
          {images.length > 0 && <Images images={images as Extract<Inline, { t: "img" }>[]} />}
        </div>
      );
    }
    case "quote":
      return <blockquote key={key}>{b.b.map((x, i) => renderBlock(x, i))}</blockquote>;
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
      return (
        <pre key={key}>
          <code>{b.text}</code>
        </pre>
      );
  }
}

function trimBreaks(c: Inline[]): Inline[] {
  let s = 0;
  let e = c.length;
  while (s < e && c[s]?.t === "br") s++;
  while (e > s && c[e - 1]?.t === "br") e--;
  return c.slice(s, e);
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

function renderInline(i: Inline, key: number): ReactNode {
  switch (i.t) {
    case "text":
      return styled(i.v, i.s, key);
    case "br":
      return <br key={key} />;
    case "mention":
      return <Mention key={key} {...i} />;
    case "tag":
      return (
        <Link
          key={key}
          to="/search"
          search={{ q: `#${i.v}` }}
          onClick={(e) => e.stopPropagation()}
          className="text-link decoration-1 underline-offset-[3px] hover:underline"
        >
          #{i.v}
        </Link>
      );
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

function Images({ images }: { images: Img[] }) {
  const [open, setOpen] = useState<Img | null>(null);
  const n = images.length;
  // Two to four share a box of fixed shape, each filling its cell; three
  // put the first one tall on the left.
  return (
    <div className={cn("mt-2.5 grid gap-1.5", n === 2 && "aspect-[2/1] grid-cols-2", n > 2 && "aspect-[3/2] grid-cols-2 grid-rows-2")}>
      {images.map((img, i) => (
        <button
          key={img.src}
          type="button"
          style={n === 1 ? oneImage(img) : undefined}
          // Named by the image's alt when it has one.
          aria-label={img.alt ? undefined : n > 1 ? `Image ${i + 1} of ${n}, not described` : "Image, not described"}
          onClick={(e) => {
            e.stopPropagation();
            setOpen(img);
          }}
          className={cn(
            "group/img relative block min-h-0 overflow-hidden rounded-[10px] border border-line bg-surface-2 text-left",
            n === 3 && i === 0 && "row-span-2",
            n === 1 && !(img.width && img.height) && "aspect-[16/10] w-full",
          )}
        >
          <img
            src={img.src}
            alt={img.alt}
            width={img.width}
            height={img.height}
            loading="lazy"
            decoding="async"
            className="absolute inset-0 h-full w-full object-cover transition-transform duration-500 group-hover/img:scale-[1.015]"
          />
          {img.alt && (
            <span className="absolute bottom-2 left-2 rounded-[5px] bg-black/60 px-1.5 py-0.5 font-mono text-[11px] text-white/85 opacity-0 transition-opacity group-hover/img:opacity-100">
              alt
            </span>
          )}
        </button>
      ))}
      <Dialog
        open={!!open}
        onOpenChange={(o) => !o && setOpen(null)}
        title={open?.alt || "Image"}
        className="top-[6vh] w-[min(1100px,calc(100vw-32px))] overflow-hidden bg-canvas p-0"
      >
        {open && (
          <figure>
            <img src={open.src} alt={open.alt} className="max-h-[78vh] w-full bg-black object-contain" />
            {(open.alt || open.title) && (
              <figcaption className="flex items-baseline justify-between gap-4 px-4 py-3 text-small text-muted">
                <span>{open.alt}</span>
                <a
                  href={open.orig}
                  target="_blank"
                  rel="noopener noreferrer"
                  className="shrink-0 font-mono text-meta text-faint hover:text-fg"
                >
                  original
                </a>
              </figcaption>
            )}
          </figure>
        )}
      </Dialog>
    </div>
  );
}
