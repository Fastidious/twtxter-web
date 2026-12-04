import type { Emoji } from "@/api/types.gen";

/*
 * A port of twtxter's emoji.Search: exact code, then code prefix, then a
 * later word of a code, then the words of the name. Go writes test vectors
 * for it (M3) so the two can't drift.
 */

type Entry = Emoji & { words: string };
let table: Promise<Entry[]> | undefined;

function codeWords(name: string): string {
  let out = "";
  let gap = false;
  for (const ch of name.toLowerCase()) {
    if (!/[\p{L}\p{N}]/u.test(ch)) {
      gap = out.length > 0;
      continue;
    }
    if (gap) {
      out += "_";
      gap = false;
    }
    out += ch;
  }
  return out;
}

export function loadEmoji(): Promise<Entry[]> {
  table ??= import("./data.json").then((m) => (m.default as Emoji[]).map((e) => ({ ...e, words: codeWords(e.n) })));
  return table;
}

function wordPrefix(code: string, q: string): boolean {
  for (let i = 0; i < code.length; i++) {
    if ((code[i] === "_" || code[i] === "-") && code.startsWith(q, i + 1)) return true;
  }
  return false;
}

export type Match = { emoji: Emoji; code: string };

export function searchEmoji(all: Entry[], query: string, limit = 8): Match[] {
  const q = query.toLowerCase();
  if (!q) return [];
  const nq = q.replaceAll("-", "_");
  const ranked: Match[][] = [[], [], [], []];
  for (const e of all) {
    let best = 4;
    let code = "";
    for (const c of e.k) {
      const r = c === q ? 0 : c.startsWith(q) ? 1 : wordPrefix(c, q) ? 2 : 4;
      if (r < best) {
        best = r;
        code = c;
      }
    }
    if (best === 4 && (e.words.startsWith(nq) || wordPrefix(e.words, nq))) {
      best = 3;
      code = e.k[0] ?? "";
    }
    if (best < 4) ranked[best]?.push({ emoji: e, code });
  }
  return ranked.flat().slice(0, limit);
}
