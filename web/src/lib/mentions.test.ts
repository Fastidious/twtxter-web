import { describe, expect, it } from "vitest";
import { collapseMentions, expandMentions } from "./mentions";

const lyse = "https://lyse.isobeef.org/twtxt.txt";
const movq = "https://www.uninformativ.de/twtxt.txt";

describe("collapseMentions", () => {
  it("shows mentions as they were typed, and keeps their feeds", () => {
    const raw = `biases, @<lyse ${lyse}> and @<movq ${movq}>—I think`;
    expect(collapseMentions(raw)).toEqual({ text: "biases, @lyse and @movq—I think", picked: { lyse, movq } });
  });

  it("round-trips through the pod's expansion", () => {
    for (const raw of [
      `@<lyse ${lyse}>`,
      `(@<lyse ${lyse}>) and @<movq ${movq}>.`,
      `@<lyse ${lyse}> @<movq ${movq}>`,
      `Hi @<lyse ${lyse}>,\n@<Lyse ${lyse}>!`,
      `@<foo-bar ${lyse}>'s point`,
    ]) {
      const c = collapseMentions(raw);
      expect(c.text).not.toContain("@<");
      expect(expandMentions(c.text, c.picked)).toBe(raw);
    }
  });

  it("keeps a mention whole where the pod wouldn't find it again", () => {
    for (const raw of [
      `x@<lyse ${lyse}>`, // not after a space or "("
      `@<lyse ${lyse}>@<movq ${movq}>`,
      `@<lyse ${lyse}> and @<lyse https://other.example/twtxt.txt>`, // two lyses
      `@<lyse ${lyse}> and plain @lyse`, // would expand the plain one too
      `@<${lyse}>`, // no nick
    ]) {
      expect(collapseMentions(raw)).toEqual({ text: raw, picked: {} });
    }
    expect(collapseMentions(`@<lyse ${lyse}> and @<lyse https://other.example/twtxt.txt> and @<movq ${movq}>`)).toEqual({
      text: `@<lyse ${lyse}> and @<lyse https://other.example/twtxt.txt> and @movq`,
      picked: { movq },
    });
  });

  it("leaves text without mentions alone", () => {
    expect(collapseMentions("Just words, and an email@example.com")).toEqual({
      text: "Just words, and an email@example.com",
      picked: {},
    });
  });
});
