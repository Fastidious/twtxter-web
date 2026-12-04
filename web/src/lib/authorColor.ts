import type { Theme } from "./prefs";

/**
 * Every author has a stable color, from colorSeed (fnv32a of the feed URL,
 * computed by the server). The twtxter theme derives it in OKLCH, with the
 * mode's lightness and chroma coming from CSS; the others pick from their
 * palette's list, as twtxter's theme.Palette.Author does.
 */
const lists: Record<Exclude<Theme, "twtxter">, { dark: string[]; light: string[] }> = {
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
      "#DC8A78",
      "#DD7878",
      "#EA76CB",
      "#8839EF",
      "#D20F39",
      "#E64553",
      "#FE640B",
      "#DF8E1D",
      "#40A02B",
      "#179299",
      "#04A5E5",
      "#209FB5",
      "#1E66F5",
      "#7287FD",
    ],
  },
  tokyonight: {
    dark: ["#7AA2F7", "#7DCFFF", "#BB9AF7", "#9ECE6A", "#E0AF68", "#FF9E64", "#F7768E", "#73DACA", "#B4F9F8", "#2AC3DE", "#C0CAF5"],
    light: ["#2E7DE9", "#007197", "#9854F1", "#587539", "#8C6C3E", "#B15C00", "#F52A65", "#387068", "#118C74", "#3760BF"],
  },
  gruvbox: {
    dark: ["#FB4934", "#B8BB26", "#FABD2F", "#83A598", "#D3869B", "#8EC07C", "#FE8019", "#EBDBB2"],
    light: ["#9D0006", "#79740E", "#B57614", "#076678", "#8F3F71", "#427B58", "#AF3A03", "#3C3836"],
  },
};

export function authorColor(seed: number, theme: Theme, mode: "dark" | "light"): string {
  if (theme === "twtxter") {
    const hue = (seed % 3600) / 10;
    return `oklch(var(--tx-author-l) var(--tx-author-c) ${hue})`;
  }
  const list = lists[theme][mode];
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
