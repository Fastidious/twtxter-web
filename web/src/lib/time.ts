const units: [number, string][] = [
  [60, "s"],
  [60, "m"],
  [24, "h"],
  [7, "d"],
];

/** "now", "12s", "4m", "3h", "2d", then a date: as short as twtxter's. */
export function shortAgo(ms: number, now = Date.now()): string {
  let d = Math.max(0, Math.floor((now - ms) / 1000));
  if (d < 10) return "now";
  for (const [n, u] of units) {
    if (d < n) return `${d}${u}`;
    d = Math.floor(d / n);
  }
  const date = new Date(ms);
  const sameYear = date.getFullYear() === new Date(now).getFullYear();
  return date.toLocaleDateString(
    undefined,
    sameYear ? { month: "short", day: "numeric" } : { year: "numeric", month: "short", day: "numeric" },
  );
}

/**
 * shortAgo inside a sentence, "Last twt 2d ago": the time, and the words
 * around it, since past a week it's a date ("on 3 Nov") and at first "just now".
 */
export function agoParts(ms: number, now = Date.now()): { before: string; value: string; after: string } {
  const s = shortAgo(ms, now);
  if (s === "now") return { before: "", value: "just now", after: "" };
  if (/^\d+[smhd]$/.test(s)) return { before: "", value: s, after: " ago" };
  return { before: "on ", value: s, after: "" };
}

/** The full local date and time, for tooltips and a conversation's first twt. */
export function fullTime(ms: number): string {
  return new Date(ms).toLocaleString(undefined, {
    weekday: "short",
    year: "numeric",
    month: "short",
    day: "numeric",
    hour: "2-digit",
    minute: "2-digit",
  });
}

/** "2:41" until a moment. */
export function countdown(until: number, now = Date.now()): string {
  const s = Math.max(0, Math.ceil((until - now) / 1000));
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, "0")}`;
}
