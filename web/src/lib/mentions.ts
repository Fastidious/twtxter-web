/**
 * The pod's ExpandMentions (internal/view/view.go), to the letter: Go's \s
 * is ASCII whitespace, and its \b and $ are JavaScript's without the m flag.
 */
const plain = /(^|[\t\n\f\r (])@([A-Za-z0-9_][A-Za-z0-9_.-]*)\b([^@<]|$)/gu;

/** @nick to @<nick url>, for the nicks in known, as the pod does on save. */
export function expandMentions(text: string, known: Record<string, string>): string {
  const lower = new Map(Object.entries(known).map(([nick, url]) => [nick.toLowerCase(), url]));
  const once = (s: string) =>
    s.replace(plain, (m, pre: string, nick: string, post: string) => {
      const url = lower.get(nick.toLowerCase());
      return url === undefined ? m : `${pre}@<${nick} ${url}>${post}`;
    });
  // Twice: a match takes the character after it, which may be where the next
  // mention starts ("@a @b").
  return once(once(text));
}

const full = /@<([A-Za-z0-9_][A-Za-z0-9_.-]*) ([^\s<>]+)>/gu;

/**
 * @<nick url> back to @nick, as the composer shows a mention when it's
 * written, with the URLs to send as picked so saving writes each mention as
 * it was. A mention stays whole when collapsing it wouldn't survive that:
 * its nick names two feeds here, it sits where the pod doesn't look for one,
 * or a bare @nick already in the text would pick up its URL.
 */
export function collapseMentions(text: string): { text: string; picked: Record<string, string> } {
  const urls = new Map<string, Set<string>>();
  for (const [, nick = "", url = ""] of text.matchAll(full)) {
    const key = nick.toLowerCase();
    urls.set(key, (urls.get(key) ?? new Set()).add(url));
  }
  const collapse = (keys: Set<string>) => {
    const picked: Record<string, string> = {};
    const out = text.replace(full, (m, nick: string, url: string) => {
      if (!keys.has(nick.toLowerCase())) return m;
      picked[nick] = url;
      return `@${nick}`;
    });
    return { text: out, picked };
  };
  const roundTrips = (c: { text: string; picked: Record<string, string> }) => expandMentions(c.text, c.picked) === text;

  const safe = new Set([...urls].filter(([key, set]) => set.size === 1 && roundTrips(collapse(new Set([key])))).map(([key]) => key));
  const all = collapse(safe);
  return roundTrips(all) ? all : { text, picked: {} };
}
