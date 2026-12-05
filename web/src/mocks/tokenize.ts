import type { Block, FeedRef, Inline } from "@/api/types.gen";

/**
 * A rough stand-in for twtxt's tokenizer, for twts written in the mock: the
 * real server builds rich text in Go (internal/richtext). Handles line
 * breaks (U+2028), paragraphs, "> " quotes, "- " lists, fenced code,
 * @<nick url> mentions, #tags, links, images, `code`, **bold** and *italic*.
 * As the server does, a bare link to an image shows as the image, and
 * paragraphs of nothing but images gather into one gallery.
 */
export const LS = "\u2028";

type Resolve = (nick: string, url: string) => FeedRef | undefined;

export function toBlocks(raw: string, resolve: Resolve): Block[] {
  const lines = raw.split(LS);
  const out: Block[] = [];
  let para: Inline[] = [];
  const endPara = () => {
    if (para.length) out.push({ t: "p", c: para });
    para = [];
  };
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i] ?? "";
    if (line.trim() === "") {
      endPara();
    } else if (line.startsWith("```")) {
      endPara();
      const code: string[] = [];
      for (i++; i < lines.length && !(lines[i] ?? "").startsWith("```"); i++) code.push(lines[i] ?? "");
      out.push({ t: "code", text: code.join("\n") });
    } else if (/^\s*>/.test(line)) {
      endPara();
      const q: string[] = [];
      for (; i < lines.length && /^\s*>/.test(lines[i] ?? ""); i++) q.push((lines[i] ?? "").replace(/^\s*> ?/, ""));
      i--;
      out.push({ t: "quote", b: toBlocks(q.join(LS), resolve) });
    } else if (/^\s*[-*] /.test(line)) {
      endPara();
      const items: Inline[][] = [];
      for (; i < lines.length && /^\s*[-*] /.test(lines[i] ?? ""); i++) {
        items.push(toInlines((lines[i] ?? "").replace(/^\s*[-*] /, ""), resolve));
      }
      i--;
      out.push({ t: "ul", items });
    } else {
      if (para.length) para.push({ t: "br" });
      para.push(...toInlines(line, resolve));
    }
  }
  endPara();
  return gather(out);
}

/**
 * richtext.gather: a paragraph of nothing but images joins the gallery
 * before it, across paragraphs of nothing but links.
 */
function gather(blocks: Block[]): Block[] {
  const out: Block[] = [];
  let gallery: Extract<Block, { t: "p" }> | null = null;
  for (const b of blocks) {
    if (only(b, "img")) {
      if (gallery) {
        gallery.c = [...gallery.c, ...b.c.filter((i) => i.t === "img")];
        continue;
      }
      gallery = b;
    } else if (!only(b, "link")) {
      gallery = null;
    }
    out.push(b);
  }
  return out;
}

function only(b: Block, t: Inline["t"]): b is Extract<Block, { t: "p" }> {
  if (b.t !== "p") return false;
  let found = false;
  for (const i of b.c) {
    if (i.t === t) found = true;
    else if (!(i.t === "br" || (i.t === "text" && !i.v.trim()))) return false;
  }
  return found;
}

/** richtext.BareImage: the formats the image proxy reads. */
const imagePath = /\.(png|jpe?g|gif|webp)$/i;

function bareImage(url: string): boolean {
  try {
    return imagePath.test(new URL(url).pathname);
  } catch {
    return false;
  }
}

const inlineRe =
  /(@<([^\s>]+) ([^>]+)>)|(@<(https?:\/\/[^>]+)>)|(!\[([^\]]*)\]\(([^)\s]+)(?: "([^"]*)")?\))|(\[([^\]]+)\]\(([^)\s]+)\))|(`([^`]+)`)|(\*\*([^*]+)\*\*)|(\*([^*]+)\*|_([^_]+)_)|((?:https?|gemini|gopher):\/\/[^\s<>()]+[^\s<>().,;:!?'"])|(#([\p{L}\p{N}_-]+))/gu;

export function toInlines(text: string, resolve: Resolve): Inline[] {
  const out: Inline[] = [];
  let last = 0;
  const pushText = (v: string, s = 0) => {
    if (!v) return;
    const prev = out[out.length - 1];
    if (prev?.t === "text" && (prev.s ?? 0) === s) prev.v += v;
    else out.push(s ? { t: "text", v, s } : { t: "text", v });
  };
  for (const m of text.matchAll(inlineRe)) {
    pushText(text.slice(last, m.index));
    last = (m.index ?? 0) + m[0].length;
    if (m[1]) {
      const ref = resolve(m[2] ?? "", m[3] ?? "");
      out.push({ t: "mention", nick: ref?.nick ?? m[2] ?? "", url: m[3], feedId: ref?.id, handle: ref?.handle, ambiguous: ref?.ambiguous });
    } else if (m[4]) {
      const ref = resolve("", m[5] ?? "");
      out.push({ t: "mention", nick: ref?.nick ?? "", url: m[5], feedId: ref?.id, handle: ref?.handle });
    } else if (m[6]) {
      out.push({ t: "img", alt: m[7] ?? "", src: m[8] ?? "", orig: m[8] ?? "", title: m[9] });
    } else if (m[10]) {
      out.push({ t: "link", text: m[11] ?? "", href: m[12] ?? "" });
    } else if (m[13]) {
      out.push({ t: "code", v: m[14] ?? "" });
    } else if (m[15]) {
      pushText(m[16] ?? "", 1);
    } else if (m[17]) {
      pushText(m[18] ?? m[19] ?? "", 2);
    } else if (m[20]) {
      out.push(bareImage(m[20]) ? { t: "img", alt: "", src: m[20], orig: m[20] } : { t: "link", text: m[20], href: m[20] });
    } else if (m[21]) {
      out.push({ t: "tag", v: m[22] ?? "" });
    }
  }
  pushText(text.slice(last));
  return out;
}

/** One line of plain text: what lists show. */
export function snippetOf(blocks: Block[]): string {
  const parts: string[] = [];
  const inl = (c: Inline[]) =>
    c
      .map((i) => {
        switch (i.t) {
          case "text":
          case "code":
            return i.v;
          case "br":
            return " ";
          case "mention":
            return `@${i.nick}`;
          case "tag":
            return `#${i.v}`;
          case "link":
            return i.text;
          case "img":
            return `▣ ${i.alt || "image"}`;
        }
        return "";
      })
      .join("");
  for (const b of blocks) {
    if (b.t === "p") parts.push(inl(b.c));
    else if (b.t === "ul") parts.push(b.items.map((it) => `• ${inl(it)}`).join(" "));
    else if (b.t === "code") parts.push(b.text.replace(/\n/g, " "));
  }
  return parts.join(" ").replace(/\s+/g, " ").trim();
}
