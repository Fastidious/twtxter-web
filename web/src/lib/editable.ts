import { collapseMentions } from "./mentions";

const LS = "\u2028";

/**
 * The text of a twt as the edit box shows it: all but the "(#hash)" a reply
 * answers, which is all the pod's edit keeps (twtxt.SplitEdit), so the
 * mentions that address it show too, and what's saved is what was shown.
 * Mentions read as @nick, with their feeds to send back as picked.
 */
export function editableText(raw: string): { text: string; picked: Record<string, string> } {
  let s = raw;
  const subject = /^\(#[a-z0-9]+\)/.exec(s);
  if (subject) {
    s = s.slice(subject[0].length).replace(/^[ \t]+/, "");
    // A quote's ", re:" is left out, its line break kept: the pod writes
    // it back when needed.
    s = s.replace(/^((?:@<[^>]+>[ \t]*)*@<[^>]+>)[ \t]*, re:[ \t]*\u2028/, `$1${LS}`);
    s = s.replace(/^[ \t\u2028]+/, "");
  }
  return collapseMentions(s.replaceAll(LS, "\n"));
}
