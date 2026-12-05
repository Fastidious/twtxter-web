import type { Theme } from "./prefs";

/**
 * Every author has a stable color, from colorSeed (fnv32a of the feed URL,
 * computed by the server). The twtxter theme derives it in OKLCH, with the
 * mode's lightness and chroma coming from CSS; the others pick from their
 * palette's list, as twtxter's theme.Palette.Author does. Colors that fell
 * short of 4.5:1 on a page or selected-row background are darkened or
 * lightened in OKLCH (same hue and chroma) until they pass; see
 * styles/contrast.test.ts.
 */
export const authorLists: Record<Exclude<Theme, "twtxter">, { dark: string[]; light: string[] }> = {
  catppuccin: {
    dark: [
      "#F5E0DC",
      "#F2CDCD",
      "#F5C2E7",
      "#CBA6F7",
      "#F38BA8",
      "#EBA0AC",
      "#FAB387",
      "#F9E2AF",
      "#A6E3A1",
      "#94E2D5",
      "#89DCEB",
      "#74C7EC",
      "#89B4FA",
      "#B4BEFE",
    ],
    light: [
      "#9F5343",
      "#A94A4C",
      "#AB3C90",
      "#8737ED",
      "#D00A38",
      "#C8243B",
      "#B54400",
      "#955B00",
      "#1E7900",
      "#00747A",
      "#006F9C",
      "#007384",
      "#145DEB",
      "#4D5DCE",
    ],
  },
  tokyonight: {
    dark: ["#7AA2F7", "#7DCFFF", "#BB9AF7", "#9ECE6A", "#E0AF68", "#FF9E64", "#F7768E", "#73DACA", "#B4F9F8", "#2AC3DE", "#C0CAF5"],
    light: ["#005AC1", "#006688", "#7C32D0", "#4A662B", "#77582A", "#924B00", "#BB0046", "#2F6760", "#006B57", "#3058B7"],
  },
  gruvbox: {
    dark: ["#FF6752", "#B8BB26", "#FABD2F", "#83A598", "#D3869B", "#8EC07C", "#FE8019", "#EBDBB2"],
    light: ["#9D0006", "#6D6800", "#8F5A00", "#076678", "#8F3F71", "#38714F", "#AF3A03", "#3C3836"],
  },
};

export function authorColor(seed: number, theme: Theme, mode: "dark" | "light"): string {
  if (theme === "twtxter") {
    const hue = (seed % 3600) / 10;
    return `oklch(var(--tx-author-l) var(--tx-author-c) ${hue})`;
  }
  const list = authorLists[theme][mode];
  return list[seed % list.length] ?? "currentColor";
}

/** fnv32a of the lower-cased URL without a trailing slash: the seed. */
export function colorSeed(url: string): number {
  const s = url.replace(/\/$/, "").toLowerCase();
  const bytes = new TextEncoder().encode(s);
  let h = 0x811c9dc5;
  for (const b of bytes) {
    h ^= b;
    h = Math.imul(h, 0x01000193) >>> 0;
  }
  return h >>> 0;
}
