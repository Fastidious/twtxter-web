import { describe, expect, it } from "vitest";
import type { Block, FeedRef, Inline } from "@/api/types.gen";
import { writtenBody } from "./written";

const feed = (nick: string): FeedRef =>
  ({ id: 1, url: `https://${nick}.example/twtxt.txt`, nick, handle: `${nick}.example`, ambiguous: false, colorSeed: 1 }) as FeedRef;
const at = (nick: string) => `@<${nick} https://${nick}.example/twtxt.txt>`;
const p = (v: string): Block => ({ t: "p", c: [{ t: "text", v }] });
const quote: Block = { t: "quote", b: [p("Lunch?")] };

const inline = (i: Inline) => (i.t === "mention" ? `@${i.nick}` : i.t === "text" ? i.v : `[${i.t}]`);
const plain = (blocks: Block[]) => blocks.map((b) => (b.t === "p" ? b.c.map(inline).join("") : `[${b.t}]`));

describe("writtenBody", () => {
  it("starts a reply with whom it addresses", () => {
    expect(plain(writtenBody({ to: [feed("ada")], raw: `(#abcdefghijkl) ${at("ada")} thank you!`, body: [p("thank you!")] }))).toEqual([
      "@ada thank you!",
    ]);
    expect(
      plain(
        writtenBody({ to: [feed("ada"), feed("bob")], raw: `${at("ada")} (#abcdefghijkl) ${at("bob")} hi`, body: [p("hi"), p("More")] }),
      ),
    ).toEqual(["@ada @bob hi", "More"]);
  });

  it("puts a quote on the line after its intro", () => {
    const raw = `(#abcdefghijkl) ${at("ada")}, re:\u2028> Lunch?\u2028\u2028Yes!`;
    expect(plain(writtenBody({ to: [feed("ada")], raw, body: [quote, p("Yes!")] }))).toEqual(["@ada, re:", "[quote]", "Yes!"]);
    const bare = `(#abcdefghijkl) ${at("ada")}\u2028> Lunch?`;
    expect(plain(writtenBody({ to: [feed("ada")], raw: bare, body: [quote] }))).toEqual(["@ada", "[quote]"]);
  });

  it("keeps a mention above text written on its own line", () => {
    expect(plain(writtenBody({ to: [feed("ada")], raw: `(#abcdefghijkl) ${at("ada")}\u2028Hello`, body: [p("Hello")] }))).toEqual([
      "@ada",
      "Hello",
    ]);
  });

  it("shows a reply that is only a mention or an image", () => {
    const raw = `(#abcdefghijkl) ${at("ada")}`;
    expect(plain(writtenBody({ to: [feed("ada")], raw, body: [] }))).toEqual(["@ada"]);
    const img: Block = { t: "p", c: [{ t: "img", alt: "", title: "", src: "/i/1", orig: "https://a.example/1.png" } as Inline] };
    expect(plain(writtenBody({ to: [feed("ada")], raw: `${raw} ![](https://a.example/1.png)`, body: [img] }))).toEqual(["@ada [img]"]);
  });

  it("leaves a twt that addresses no one as it is", () => {
    const body = [p("Hello")];
    expect(writtenBody({ raw: "Hello", body })).toBe(body);
  });
});
