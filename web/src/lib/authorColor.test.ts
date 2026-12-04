import { describe, expect, it } from "vitest";
import snapshot from "@/mocks/data/snapshot.json";
import { authorColor, colorSeed } from "./authorColor";

describe("author colors", () => {
  it("seeds from the feed URL exactly as Go does", () => {
    const feeds: { url: string; colorSeed: number }[] = snapshot.feeds;
    expect(feeds.length).toBeGreaterThan(10);
    for (const f of feeds) expect(colorSeed(f.url), f.url).toBe(f.colorSeed);
  });

  it("ignores case and a trailing slash", () => {
    expect(colorSeed("https://Example.org/twtxt.txt/")).toBe(colorSeed("https://example.org/twtxt.txt"));
  });

  it("spreads hues for twtxter and picks from the list elsewhere", () => {
    expect(authorColor(1234, "twtxter", "dark")).toBe("oklch(var(--tx-author-l) var(--tx-author-c) 123.4)");
    expect(authorColor(7, "gruvbox", "dark")).toMatch(/^#[0-9a-f]{6}$/i);
  });
});
