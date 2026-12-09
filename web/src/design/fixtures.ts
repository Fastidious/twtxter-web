// Hand-built data for the design gallery: every state a twt can be in,
// without the API, so the gallery works against the mock and the real pod
// alike. Bodies go through the mock's tokenizer, a stand-in for the Go one.
import type { Conversation, Embed, FeedRef, Twt, TwtState } from "@/api/types.gen";
import { colorSeed } from "@/lib/authorColor";
import av1 from "@/mocks/data/img/av-1.png?url";
import av2 from "@/mocks/data/img/av-2.png?url";
import av5 from "@/mocks/data/img/av-5.png?url";
import av9 from "@/mocks/data/img/av-9.png?url";
import { LS, snippetOf, toBlocks } from "@/mocks/tokenize";

let ids = 1;
function feed(nick: string, url: string, extra: Partial<FeedRef> = {}): FeedRef {
  return {
    id: ids++,
    url,
    nick,
    handle: new URL(url).host,
    ambiguous: false,
    avatar: "",
    colorSeed: colorSeed(url),
    local: false,
    ...extra,
  };
}

export const feeds = {
  ada: feed("ada", "https://home.example/~ada/twtxt.txt", { avatar: av1, local: true, sub: "own" }),
  prologic: feed("prologic", "https://prologic.example/twtxt.txt", { avatar: av2, sub: "follow" }),
  movq: feed("movq", "https://movq.example/twtxt.txt", { avatar: av5, sub: "follow" }),
  lyse: feed("lyse", "https://lyse.example/twtxt.txt", { avatar: av9, sub: "follow" }),
  mika: feed("mika", "https://mika.example/twtxt.txt", { sub: "follow" }),
  xuu: feed("xuu", "https://xuu.example/twtxt.txt", { ambiguous: true, sub: "follow" }),
  xuuPod: feed("xuu", "https://pod.example/~xuu/twtxt.txt", { ambiguous: true, handle: "pod.example", local: true, sub: "follow" }),
  newsbot: feed("newsbot", "https://newsbot.example/twtxt.txt", { bot: true, sub: "follow" }),
  stranger: feed("stranger", "https://stranger.example/twtxt.txt"),
};

/** Feeds for showing author colors: a spread of seeds. */
export const sampleAuthors = [
  "ada",
  "prologic",
  "movq",
  "lyse",
  "mika",
  "xuu",
  "eaplme",
  "wren",
  "juniper",
  "oskar",
  "tomas",
  "bender",
].map((nick) => feed(nick, `https://${nick}.example/twtxt.txt`));

/** A picture to stand in for an upload: a sky, a sun and some water. */
export function picture(w: number, h: number, hue: number): string {
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="${w}" height="${h}" viewBox="0 0 ${w} ${h}">
<defs><linearGradient id="s" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="hsl(${hue} 62% 64%)"/><stop offset="1" stop-color="hsl(${hue + 40} 58% 30%)"/></linearGradient></defs>
<rect width="${w}" height="${h}" fill="url(#s)"/><circle cx="${w * 0.64}" cy="${h * 0.52}" r="${Math.min(w, h) * 0.13}" fill="hsl(42 95% 72%)"/>
<rect y="${h * 0.62}" width="${w}" height="${h * 0.38}" fill="rgba(10,20,40,.5)"/></svg>`;
  // A blob URL, as the composer's previews are, so a strict CSP allows it
  // the same way (img-src blob:).
  return URL.createObjectURL(new Blob([svg], { type: "image/svg+xml" }));
}

const now = Date.now();
let seq = 0;
const resolve = (_nick: string, url: string) => Object.values(feeds).find((f) => f.url === url);

type Opts = { ago?: number; to?: FeedRef[]; replies?: number; embeds?: Embed[]; state?: Partial<TwtState> };

function twt(f: FeedRef, text: string, o: Opts = {}): Twt {
  const raw = text.replaceAll("\n", LS);
  const body = toBlocks(raw, resolve);
  const hash = `dsgn${(seq++).toString(32).padStart(8, "a")}`;
  const createdAt = now - (o.ago ?? 60) * 1000;
  return {
    hash,
    hashVersion: 1,
    feed: f,
    createdAt,
    tsRaw: new Date(createdAt).toISOString().replace(/\.\d+Z$/, "Z"),
    root: hash,
    to: o.to,
    body,
    snippet: snippetOf(body),
    raw,
    replyCount: o.replies ?? 0,
    embeds: o.embeds,
    state: { read: true, bookmarked: false, dim: false, own: false, present: true, archived: false, ...o.state },
  };
}

const img = (alt: string, w: number, h: number, hue: number) => `![${alt}](${picture(w, h, hue)})`;
const m = (f: FeedRef) => `@<${f.nick} ${f.url}>`;

const quoted = twt(feeds.lyse, "Archived feeds should stay readable forever. `# prev` makes that cheap.", { ago: 86_400 });

/** Each twt state the gallery shows, with what it demonstrates. */
export const twtStates: { name: string; note: string; twt: Twt; selected?: boolean }[] = [
  {
    name: "Read",
    note: "The resting state.",
    twt: twt(feeds.prologic, "Shipped a small fix to the feed parser: blank lines in metadata no longer end the header.", {
      ago: 300,
      replies: 3,
    }),
  },
  {
    name: "Unread",
    note: "Marked at the left edge until it's read.",
    twt: twt(feeds.movq, "Hot take: the best feature of twtxt is that you can read it with `curl`.", { ago: 900, state: { read: false } }),
  },
  {
    name: "Selected",
    note: "j and k move the selection; it's also the list's tab stop.",
    selected: true,
    twt: twt(feeds.mika, "Anyone else keep their feed in a git repo? The history is half the fun.", { ago: 1_200 }),
  },
  {
    name: "Reply",
    note: "Who it answers, under the author.",
    twt: twt(feeds.lyse, `${m(feeds.mika)} Mine is, with a hook that publishes on push.`, { ago: 1_500, to: [feeds.mika] }),
  },
  {
    name: "Same nick, two feeds",
    note: "When nicks collide, the domain says which is which.",
    twt: twt(feeds.xuu, "Morning all ☕ who's up for a #twtxt meetup?", { ago: 2_000 }),
  },
  {
    name: "",
    note: "",
    twt: twt(feeds.xuuPod, "I'm the other xuu 👋 different pod, same nick.", { ago: 2_100 }),
  },
  {
    name: "Bot",
    note: "Feeds that say they're automated.",
    twt: twt(feeds.newsbot, "[Go 1.27.5 released](https://go.dev/doc/devel/release) with security fixes for net/http", {
      ago: 3_000,
      embeds: [
        {
          kind: "link",
          link: {
            url: "https://go.dev/doc/devel/release",
            site: "go.dev",
            title: "Release History",
            description: "This page summarizes the changes between official stable releases of Go.",
          },
        },
      ],
    }),
  },
  {
    name: "Yours, held",
    note: "Posts when the hold ends, or at once with Post now.",
    twt: twt(feeds.ada, `Thinking of starting a twtxt reading group: one essay a week, replies in a thread. Who's in? ${m(feeds.mika)}`, {
      ago: 30,
      state: { own: true, held: { releaseAt: now + 150_000 } },
    }),
  },
  {
    name: "Rich text",
    note: "Markdown the spec allows: emphasis, code, links, quotes, lists.",
    twt: twt(
      feeds.prologic,
      "Notes from the **spec call**, *briefly*:\n> hashes stay 12 characters\n- `# prev` for archives\n- `# follow` lines are public\nFull notes: https://twtxt.example/notes/2026/12/spec-call-with-a-rather-long-path",
      { ago: 4_000, replies: 12 },
    ),
  },
  {
    name: "Code",
    note: "A long line scrolls, cut off before the copy button, which stays at the top.",
    twt: twt(
      feeds.movq,
      "Yesterday's last note, straight into my feed:\n```sh\n# the newest note, without its bullet\ntail -n1 ~/notes/reading.md | sed 's/^- //' | twt --feed ~/public_html/twtxt.txt --hold 3m\n```",
      { ago: 4_500 },
    ),
  },
  {
    name: "One image",
    note: "At most 420px tall.",
    twt: twt(feeds.lyse, `Low tide this evening.\n${img("The bay at low tide, the sun just above the water", 1600, 1000, 210)}`, {
      ago: 5_000,
    }),
  },
  {
    name: "Two images",
    note: "Two to four share a box of fixed shape.",
    twt: twt(feeds.movq, `Before and after.\n${img("", 1600, 1000, 200)}\n${img("", 900, 1200, 330)}`, { ago: 5_200 }),
  },
  {
    name: "Three images",
    note: "The first takes the tall cell.",
    twt: twt(feeds.mika, `${img("", 900, 1300, 260)}\n${img("", 1600, 1000, 90)}\n${img("", 1200, 900, 0)}`, { ago: 5_400 }),
  },
  {
    name: "Four images",
    note: "",
    twt: twt(
      feeds.prologic,
      `The four seasons from my window.\n${img("", 1600, 1000, 120)}\n${img("", 900, 1200, 30)}\n${img("", 1000, 1000, 200)}\n${img("", 2400, 800, 280)}`,
      {
        ago: 5_600,
      },
    ),
  },
  {
    name: "Five images",
    note: "Posted one to a paragraph, bare links among them: one gallery, four tiles, the last counting the rest.",
    twt: twt(
      feeds.movq,
      `Various old Vims on various old OSes:\n\n${img("", 640, 400, 200)}\n\n${img("", 720, 400, 30)}\n\n${img("", 640, 480, 120)}\n\nhttps://movq.example/v/vim53-dos-32bit.mp4\n\n${img("", 800, 600, 280)}\n\n${img("", 1024, 768, 330)}`,
      { ago: 5_800 },
    ),
  },
  {
    name: "Image unavailable",
    note: "An image that won't load leaves a placeholder in the box it had, so nothing moves; the viewer still links to the original. A link card's picture keeps its square.",
    twt: twt(
      feeds.lyse,
      "I just dug out this photo from a year and a half ago.\n![The bike, parked at the scout yard](/missing/bike.jpg)",
      {
        ago: 5_900,
        embeds: [
          {
            kind: "link",
            link: {
              url: "https://lyse.example/2024/11/scout-yard",
              site: "lyse.example",
              title: "November at the scout yard",
              description: "Photos from the autumn work weekend.",
              image: "/missing/card.png",
            },
          },
        ],
      },
    ),
  },
  {
    name: "",
    note: "",
    twt: twt(feeds.movq, `Before and after.\n${img("", 1600, 1000, 200)}\n![](/missing/after.jpg)`, { ago: 5_950 }),
  },
  {
    name: "Quoting a twt",
    note: "A twt that links another shows it as a card.",
    twt: twt(feeds.movq, "This, exactly.", { ago: 6_000, embeds: [{ kind: "twt", twt: quoted }] }),
  },
  {
    name: "Video",
    note: "A YouTube link shows the video's still, from the pod, in a box of the video's shape. Play swaps in YouTube's cookieless player in the same box: until then the browser asks YouTube for nothing. One video plays at a time.",
    twt: twt(feeds.mika, "Rewatched this with the kids. Holds up. https://www.youtube.com/watch?v=aqz-KE-bpKQ&t=1m5s", {
      ago: 6_100,
      embeds: [
        {
          kind: "video",
          video: {
            provider: "youtube",
            id: "aqz-KE-bpKQ",
            url: "https://www.youtube.com/watch?v=aqz-KE-bpKQ&t=1m5s",
            start: 65,
            title: "Big Buck Bunny 60fps 4K - Official Blender Foundation Short Film",
            thumb: picture(480, 270, 150),
          },
        },
      ],
    }),
  },
  {
    name: "",
    note: "A Short stands 9:16. Until the pod has a video's title, the still says only where it plays from.",
    twt: twt(feeds.lyse, "Ten seconds of calm. https://youtube.com/shorts/YE7VzlLtp-4", {
      ago: 6_150,
      embeds: [
        {
          kind: "video",
          video: {
            provider: "youtube",
            id: "YE7VzlLtp-4",
            url: "https://youtube.com/shorts/YE7VzlLtp-4",
            vertical: true,
            thumb: picture(270, 480, 20),
          },
        },
      ],
    }),
  },
  {
    name: "Bookmarked",
    note: "The bookmark fills in.",
    twt: twt(feeds.lyse, "A twtxt client in 200 lines of shell, for the curious.", { ago: 7_000, state: { bookmarked: true } }),
  },
  {
    name: "Filtered",
    note: "Matches a filter set to dim rather than hide.",
    twt: twt(feeds.stranger, "Buy followers now!!! Limited time offer.", { ago: 8_000, state: { dim: true } }),
  },
];

const convRoot = twt(feeds.prologic, "What should the pod do with feeds nobody follows any more? Keep them, or let them go?", {
  ago: 40_000,
  replies: 5,
});
const convLatest = twt(feeds.lyse, "Keep the twts, stop fetching. Someone may come back to the thread.", {
  ago: 600,
  to: [feeds.prologic],
});

export const conversations: { name: string; note: string; conv: Conversation }[] = [
  {
    name: "A conversation",
    note: "Its first twt, and the latest reply below it.",
    conv: {
      rootHash: convRoot.hash,
      root: convRoot,
      latest: convLatest,
      replies: 5,
      unread: 2,
      participants: [feeds.prologic, feeds.lyse, feeds.movq, feeds.mika],
      activeAt: convLatest.createdAt,
    },
  },
  {
    name: "Its first twt unseen",
    note: "Replies to a twt from a feed nobody here follows.",
    conv: {
      rootHash: "x3k2m7qplrvd",
      latest: convLatest,
      replies: 2,
      unread: 0,
      participants: [feeds.lyse, feeds.mika],
      activeAt: convLatest.createdAt,
    },
  },
];

/** A twt to reply to and to edit, from the gallery's composer buttons. */
export const composeTargets = { reply: twtStates[0]?.twt as Twt, own: twtStates[7]?.twt as Twt };
