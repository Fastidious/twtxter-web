import { describe, expect, it } from "vitest";
import { editableText } from "./editable";

const joe = "https://j.example/twtxt.txt";
const LS = "\u2028";

describe("editableText", () => {
  it("leaves out a reply's subject, and shows the mentions that address it", () => {
    expect(editableText(`(#abc) @<joe ${joe}> hello there`)).toEqual({ text: "@joe hello there", picked: { joe } });
    expect(editableText("(#abc) plain reply")).toEqual({ text: "plain reply", picked: {} });
  });

  it("shows a mention the first sentence starts with as written", () => {
    expect(editableText(`(#abc) @<joe ${joe}>, can you check?`).text).toBe("@joe, can you check?");
    expect(editableText(`(#abc) @<joe ${joe}> can you check?`).text).toBe("@joe can you check?");
  });

  it("leaves out a quote's intro, keeping its line break", () => {
    expect(editableText(`(#abc) @<joe ${joe}>, re:${LS}> quoted${LS}${LS}mine`).text).toBe("@joe\n> quoted\n\nmine");
    expect(editableText(`(#abc)${LS}> my own words${LS}${LS}more`).text).toBe("> my own words\n\nmore");
    expect(editableText(`(#abc) @<joe ${joe}>, re: what you said`).text).toBe("@joe, re: what you said");
  });

  it("shows a twt without a subject whole", () => {
    expect(editableText(`@<joe ${joe}> not a reply`).text).toBe("@joe not a reply");
  });
});
