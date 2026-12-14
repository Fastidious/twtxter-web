import type { Block, Inline, Twt } from "@/api/types.gen";

// Addressing the text doesn't follow on the same line: a quote after its
// ", re:", or a line break of the author's.
const OWN_LINE = /^(?:\(#[^)]*\)|@<[^>]+>|[ \t])+(, re:[ \t]*)?\u2028/;

/**
 * A twt's text as written, as twtxter's conversations show it: starting
 * with the mentions that address a reply, which its body leaves out for
 * the "to" line of a list. Most replies carry the hash of the conversation
 * whoever they answer, so there the mention is all that says who.
 */
export function writtenBody({ to, raw, body }: Pick<Twt, "to" | "raw" | "body">): Block[] {
  if (!to?.length) return body;
  const lead = to.flatMap((f, i): Inline[] => {
    const m: Inline = { t: "mention", nick: f.nick, url: f.url, feedId: f.id || undefined, handle: f.handle, ambiguous: f.ambiguous };
    return i ? [{ t: "text", v: " " }, m] : [m];
  });
  const own = OWN_LINE.exec(raw);
  const [first, ...rest] = body;
  if (first?.t === "p" && !own) return [{ t: "p", c: [...lead, { t: "text", v: " " }, ...first.c] }, ...rest];
  if (own?.[1]) lead.push({ t: "text", v: ", re:" });
  return [{ t: "p", c: lead }, ...body];
}
