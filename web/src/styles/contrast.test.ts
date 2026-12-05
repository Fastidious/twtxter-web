import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";
import { authorLists } from "@/lib/authorColor";
import { hex, nearestPassing, oklch, ratio, toHex } from "@/lib/contrast";

// Read from disk: vitest stubs out CSS imports, even ?raw ones.
const css = readFileSync(new URL("./themes.css", import.meta.url), "utf8");

// Every theme and mode, as token -> value.
const looks = [...css.matchAll(/\[data-theme="(\w+)"\]\[data-mode="(\w+)"\]\s*\{([^}]*)\}/g)].map(([, theme, mode, body]) => ({
  name: `${theme}:${mode}`,
  theme: theme as keyof typeof authorLists | "twtxter",
  mode: mode as "dark" | "light",
  t: Object.fromEntries([...(body ?? "").matchAll(/--tx-([\w-]+):\s*([^;]+);/g)].map(([, k, v]) => [k, (v ?? "").trim()])),
}));

// The backgrounds text sits on: the page, raised surfaces, hover, selection.
const BGS = ["canvas", "surface", "surface-2", "surface-sel"];
// Text tokens: WCAG AA for normal text, 4.5:1 on all of them.
const TEXT = ["text", "muted", "faint", "accent", "link", "mention", "warn", "error", "success", "unread"];
const AA = 4.5;

function check(fg: string, bgNames: string[], t: Record<string, string>) {
  const bgs = bgNames.map((b) => t[b] as string);
  const worst = Math.min(...bgs.map((b) => ratio(hex(fg), hex(b))));
  return { worst, fix: worst < AA ? nearestPassing(fg, bgs, AA + 0.05) : undefined };
}

describe("theme contrast (WCAG AA)", () => {
  it("parses all eight looks", () => {
    expect(looks.map((l) => l.name).sort()).toEqual(
      ["catppuccin", "gruvbox", "tokyonight", "twtxter"].flatMap((t) => [`${t}:dark`, `${t}:light`]),
    );
  });

  for (const look of looks) {
    describe(look.name, () => {
      it("text tokens on every background", () => {
        const bad = TEXT.flatMap((k) => {
          const { worst, fix } = check(look.t[k] as string, BGS, look.t);
          return worst < AA ? [`${k} ${look.t[k]} is ${worst.toFixed(2)}:1, try ${fix}`] : [];
        });
        expect(bad).toEqual([]);
      });

      it("keeps text, muted and faint as three distinct tiers", () => {
        const on = (k: string) => ratio(hex(look.t[k] as string), hex(look.t.canvas as string));
        expect(on("text") / on("muted")).toBeGreaterThanOrEqual(1.3);
        expect(on("muted") / on("faint")).toBeGreaterThanOrEqual(1.2);
      });

      it("code on its background, and text on the accent", () => {
        const pairs: [string, string][] = [
          ["code", "code-bg"],
          ["on-accent", "accent"],
        ];
        const bad = pairs.flatMap(([fg, bg]) => {
          const r = ratio(hex(look.t[fg] as string), hex(look.t[bg] as string));
          return r < AA ? [`${fg} on ${bg} is ${r.toFixed(2)}:1`] : [];
        });
        expect(bad).toEqual([]);
      });

      it("every author color", () => {
        // twtxter computes them in OKLCH, at hues in tenths of a degree;
        // sampling every half degree, with headroom for how browsers round.
        const computed = look.theme === "twtxter";
        const colors: string[] =
          look.theme === "twtxter"
            ? Array.from({ length: 720 }, (_, h) => toHex(oklch(Number(look.t["author-l"]), Number(look.t["author-c"]), h / 2)))
            : authorLists[look.theme][look.mode];
        const min = computed ? AA + 0.1 : AA;
        const bad = [...new Set(colors)].flatMap((c) => {
          const { worst, fix } = check(c, BGS, look.t);
          return worst < min ? [`${c} is ${worst.toFixed(2)}:1, try ${fix}`] : [];
        });
        expect(bad).toEqual([]);
      });
    });
  }
});
