/**
 * The prototype's reading of a search, enough to show what the pod's does
 * (twtxter's search package): words, #tags, from:nick, and dates as a day
 * (7 Dec 2025, Dec 7 2025, 2025-12-07), a month (Nov 2024) or a year
 * (2024), alone or after since, after, before or until. The pod reads
 * many more forms.
 */

const monthNames = ["jan", "feb", "mar", "apr", "may", "jun", "jul", "aug", "sep", "oct", "nov", "dec"];
const longMonths = [
  "January",
  "February",
  "March",
  "April",
  "May",
  "June",
  "July",
  "August",
  "September",
  "October",
  "November",
  "December",
];

export type MockSearch = {
  words: string[];
  tags: string[];
  from?: string;
  since?: number;
  until?: number;
  match: string;
  dates: string;
};

type Span = { start: number; end: number; label: string; day: boolean };

const month = (w = "") => {
  const i = monthNames.indexOf(w.toLowerCase().replace(/\.$/, "").slice(0, 3));
  return i >= 0 && (w.length <= 4 || longMonths[i]?.toLowerCase().startsWith(w.toLowerCase())) ? i : -1;
};
const year = (w = "") => (/^(19[7-9]\d|20\d\d)$/.test(w) ? Number(w) : 0);
const dayNum = (w = "") => {
  const m = w.match(/^(\d{1,2})(st|nd|rd|th)?$/);
  const d = m ? Number(m[1]) : 0;
  return d >= 1 && d <= 31 ? d : 0;
};

function daySpan(y: number, m: number, d: number, dayFirst: boolean): Span | undefined {
  const start = new Date(y, m, d);
  if (start.getMonth() !== m) return undefined;
  const label = dayFirst ? `${d} ${longMonths[m]} ${y}` : `${longMonths[m]} ${d}, ${y}`;
  return { start: start.getTime(), end: new Date(y, m, d + 1).getTime(), label, day: true };
}

/** The date ws starts with, and how many words it took. */
function date(ws: string[], dayFirst: boolean): [Span, number] | undefined {
  const [a, b, c] = ws.map((w) => w.replace(/,$/, ""));
  let s: Span | undefined;
  if (dayNum(a) && month(b) >= 0 && year(c)) s = daySpan(year(c), month(b), dayNum(a), dayFirst);
  else if (month(a) >= 0 && dayNum(b) && year(c)) s = daySpan(year(c), month(a), dayNum(b), dayFirst);
  if (s) return [s, 3];
  if (month(a) >= 0 && year(b)) {
    const y = year(b);
    const m = month(a);
    return [{ start: new Date(y, m, 1).getTime(), end: new Date(y, m + 1, 1).getTime(), label: `${longMonths[m]} ${y}`, day: false }, 2];
  }
  const iso = a?.match(/^(\d{4})-(\d{1,2})-(\d{1,2})$/);
  if (iso && year(iso[1])) {
    s = daySpan(Number(iso[1]), Number(iso[2]) - 1, Number(iso[3]), dayFirst);
    return s && [s, 1];
  }
  if (year(a))
    return [{ start: new Date(year(a), 0, 1).getTime(), end: new Date(year(a) + 1, 0, 1).getTime(), label: a ?? "", day: false }, 1];
  return undefined;
}

export function readSearch(q: string, dayFirst: boolean): MockSearch {
  const toks = q.match(/"[^"]*"?|\S+/g) ?? [];
  const out: MockSearch = { words: [], tags: [], match: "", dates: "" };
  const match: string[] = [];
  const dates: string[] = [];
  for (let i = 0; i < toks.length; ) {
    const t = toks[i] ?? "";
    const w = t.toLowerCase();
    const bound = ["since", "after", "before", "until"].includes(w);
    const d = !t.startsWith('"') && date(toks.slice(bound ? i + 1 : i, i + 4), dayFirst);
    if (d) {
      const [s, n] = d;
      const since = w === "since" ? s.start : w === "after" ? s.end : bound ? undefined : s.start;
      const until = w === "before" ? s.start : w === "until" ? s.end : bound ? undefined : s.end;
      if (since !== undefined) out.since = Math.max(out.since ?? since, since);
      if (until !== undefined) out.until = Math.min(out.until ?? until, until);
      dates.push(bound ? `${w} ${s.label}` : `${s.day ? "on" : "in"} ${s.label}`);
      i += n + (bound ? 1 : 0);
      continue;
    }
    match.push(t);
    const from = t.match(/^from:(\S+)$/i);
    const tag = t.match(/^#([\p{L}\p{N}_-]*[\p{L}\p{N}_])/u);
    if (from?.[1]) out.from = from[1].toLowerCase();
    else if (tag?.[1]) out.tags.push(tag[1].toLowerCase());
    else out.words.push(...w.split(/[^\p{L}\p{N}]+/u).filter(Boolean));
    i++;
  }
  out.match = match.join(" ");
  out.dates = dates.join(" and ");
  return out;
}

/** A twt's #tags, lower case. */
export const tagsOf = (raw: string) =>
  new Set(
    [...raw.matchAll(/(?:^|[^\p{L}\p{N}_&/#])#(?:<(\S+) [^>]+>|([\p{L}\p{N}_-]*[\p{L}\p{N}_]))/gu)].map((m) =>
      (m[1] ?? m[2] ?? "").toLowerCase(),
    ),
  );
