import { authorColor, colorSeed } from "@/lib/authorColor";
import { usePrefs } from "@/lib/prefs";

/** The author's color in the current theme. */
export function useInk(seed: number | undefined, url?: string): string {
  const { theme, mode } = usePrefs();
  const s = seed || (url ? colorSeed(url) : 0);
  return authorColor(s, theme, mode);
}

/** A function from seed to color, for lists of authors. */
export function useInks() {
  const { theme, mode } = usePrefs();
  return (seed: number) => authorColor(seed, theme, mode);
}
