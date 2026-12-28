import type {
  App,
  Block,
  Card,
  Conversation,
  Counts,
  Feed,
  FeedRef,
  Filter,
  FilterRequest,
  Follower,
  Followers,
  FollowItem,
  FollowRequest,
  Inline,
  Mutes,
  Page,
  Passkey,
  PostRequest,
  ReadRequest,
  ReplyPrefill,
  Search,
  Settings,
  Suggestion,
  Thread,
  ThreadNode,
  Twt,
  Upload,
} from "@/api/types.gen";
import { imageLine, MaxImagesPerTwt } from "@/lib/attach";
import snapshotJson from "./data/snapshot.json";
import { readSearch, tagsOf } from "./search";
import { LS, snippetOf, toBlocks } from "./tokenize";
import type { MockTwt, Snapshot } from "./types";

/**
 * The mock pod: the snapshot made live. Times are shifted so the data is
 * as fresh as when it was generated, and "mock:" image names become the
 * asset URLs Vite serves.
 */

const assets = import.meta.glob("./data/img/*", { eager: true, query: "?url", import: "default" }) as Record<string, string>;
const timeKeys = new Set(["createdAt", "lastFetch", "activeAt", "sessionEnd", "generatedAt"]);

function hydrate(): Snapshot {
  const raw = snapshotJson as unknown as Snapshot;
  const shift = Date.now() - raw.generatedAt;
  return JSON.parse(JSON.stringify(raw), (k, v) => {
    if (typeof v === "string" && v.startsWith("mock:")) return assets[`./data/img/${v.slice(5)}`] ?? "";
    if (typeof v === "number" && timeKeys.has(k) && v > 0) return v + shift;
    return v;
  });
}

// The prototype keeps settings across reloads, as the server would.
const SETTINGS_KEY = "twtxter.mock.settings";
function savedSettings(): Partial<Settings> {
  try {
    return JSON.parse(globalThis.localStorage?.getItem(SETTINGS_KEY) ?? "{}");
  } catch {
    return {};
  }
}

export type MockEvent = { event: string; data: unknown };
type View = "timeline" | "unread" | "mentions" | "pod" | "bookmarks";

const norm = (u: string) => u.toLowerCase().replace(/\/+$/, "");
const b32 = "abcdefghijklmnopqrstuvwxyz234567";
const randomHash = () => Array.from({ length: 12 }, () => b32[Math.floor(Math.random() * 32)]).join("");
const tsRaw = (ms: number) => new Date(Math.floor(ms / 1000) * 1000).toISOString().replace(".000Z", "Z");

export class MockDB {
  snap: Snapshot;
  me: Feed;
  settings: Settings;
  feeds = new Map<number, Feed>();
  twts = new Map<string, MockTwt>();
  read = new Set<string>();
  bookmarks = new Set<string>();
  subs = new Map<number, string>();
  mutes = new Set<number>();
  threadMutes = new Map<string, number>(); // root: when muted
  passkeys: Passkey[] = [
    { id: 1, name: "iCloud Keychain", createdAt: Date.now() - 40 * 86400_000, usedAt: Date.now() - 2 * 3600_000 },
    { id: 2, name: "Chrome on Windows", createdAt: Date.now() - 9 * 86400_000 },
  ];
  apps: App[] = [
    { id: 1, name: "twtxter on laptop", createdAt: Date.now() - 6 * 86400_000, usedAt: Date.now() - 4 * 60_000, ip: "203.0.113.7" },
  ];
  filters: Filter[] = [];
  private nextFilterId = 1;
  private compiled = new Map<number, (text: string) => boolean>();
  loadedArchives = new Set<number>();
  sessionEnd: number;
  holdUntil = 0;
  private holdTimer: ReturnType<typeof setTimeout> | undefined;
  private listeners = new Set<(e: MockEvent) => void>();
  private nextFeedId = 1000;
  // What the viewer calls the feeds they renamed.
  private names = new Map<number, string>();
  // Uploads live in memory, as blobs served at /media/<id>.<ext>.
  private uploads = new Map<string, Upload & { blob: Blob }>();

  constructor() {
    this.snap = hydrate();
    this.settings = { ...this.snap.settings, ...savedSettings() };
    this.sessionEnd = this.snap.sessionEnd;
    for (const f of this.snap.feeds) {
      this.feeds.set(f.id, f);
      this.subs.set(f.id, f.sub ?? "");
    }
    this.me = this.feeds.get(this.snap.user.feed.id) as Feed;
    for (const t of this.snap.twts) {
      this.twts.set(t.hash, t);
      if (t.state.read) this.read.add(t.hash);
    }
    for (const h of this.snap.bookmarks) this.bookmarks.add(h);
    // ?scenario=cert: lin's Gemini server presents a new certificate.
    const lin = [...this.feeds.values()].find((f) => f.url.startsWith("gemini://"));
    if (lin && new URLSearchParams(globalThis.location?.search ?? "").get("scenario") === "cert") {
      const day = 86_400_000;
      lin.status = "cert_changed";
      lin.cert = {
        server: "lin.example:1965",
        name: "lin.example",
        trusted: "9f2c4e1ab07d53c8e6f1a2b4c9d0e7f3a5b8c1d2e4f6a7b9c0d1e2f3a4b5c6d7",
        trustedAt: Date.now() - 200 * day,
        trustedUntil: Date.now() + 165 * day,
        presented: "4be17c09d2a3f58e6b1c7d4a0f9e2b3c8d5a6f1e7b2c9d0a3e4f5b6c7d8e9f0a",
        presentedUntil: Date.now() + 365 * day,
      };
    }
    // ?scenario=blocked: a feed's server refuses the pod's User-Agent.
    const blocked = [...this.feeds.values()].find(
      (f) => !f.local && f.sub === "follow" && f.status === "ok" && !f.url.startsWith("gemini://"),
    );
    if (blocked && new URLSearchParams(globalThis.location?.search ?? "").get("scenario") === "blocked") {
      blocked.status = "error";
      blocked.error = "HTTP 403 Forbidden";
    }
    if (this.snap.held) {
      const held = this.snap.held;
      this.holdUntil = Date.now() + this.snap.holdIn * 1000;
      held.state.held = { releaseAt: this.holdUntil };
      this.twts.set(held.hash, held);
      this.read.add(held.hash);
      this.scheduleRelease();
    }
  }

  // Events (the SSE stream).

  subscribe(fn: (e: MockEvent) => void) {
    this.listeners.add(fn);
    return () => this.listeners.delete(fn);
  }

  emit(event: string, data: unknown) {
    for (const fn of this.listeners) fn({ event, data });
  }

  // Shaping twts for the viewer.

  ref(f: Feed | FeedRef): FeedRef {
    const { id, url, handle, ambiguous, avatar, colorSeed, local, bot } = f;
    const own = this.feeds.get(id)?.nick ?? f.nick;
    const nick = (this.subs.get(id) === "follow" && this.names.get(id)) || own;
    return {
      id,
      url,
      nick,
      ownNick: nick === own ? undefined : own,
      handle,
      ambiguous,
      avatar,
      colorSeed,
      local,
      bot,
      sub: this.subs.get(id) || undefined,
      muted: this.mutes.has(id) || undefined,
    };
  }

  private kids(): Map<string, MockTwt[]> {
    const m = new Map<string, MockTwt[]>();
    for (const t of this.twts.values()) {
      if (!t.parent) continue;
      const list = m.get(t.parent) ?? [];
      list.push(t);
      m.set(t.parent, list);
    }
    return m;
  }

  private count(hash: string, kids: Map<string, MockTwt[]>, seen = new Set<string>()): number {
    let n = 0;
    for (const k of kids.get(hash) ?? []) {
      if (seen.has(k.hash)) continue;
      seen.add(k.hash);
      n += 1 + this.count(k.hash, kids, seen);
    }
    return n;
  }

  present(t: MockTwt, kids = this.kids()): Twt {
    const { reply: _r, branchReply: _b, ...twt } = t;
    const feed = this.feeds.get(t.feed.id);
    return {
      ...twt,
      feed: this.ref(feed ?? t.feed),
      to: t.to?.map((r) => (r.id && this.feeds.get(r.id) ? this.ref(this.feeds.get(r.id) as Feed) : r)),
      replyCount: this.count(t.hash, kids),
      state: {
        ...t.state,
        read: this.read.has(t.hash),
        bookmarked: this.bookmarks.has(t.hash),
        dim: this.filtered(t) === "dim",
      },
    };
  }

  /** What the viewer's filters do to a twt by someone else, as twtxter's. */
  private filtered(t: MockTwt): "hide" | "dim" | undefined {
    if (t.state.own) return undefined;
    let dim = false;
    for (const f of this.filters) {
      if (!this.compiled.get(f.id)?.(t.raw)) continue;
      if (f.action === "hide") return "hide";
      dim = true;
    }
    return dim ? "dim" : undefined;
  }

  private visible(t: MockTwt): boolean {
    if (this.mutes.has(t.feed.id)) return false;
    if (this.filtered(t) === "hide") return false;
    if (this.settings.hideBots && t.feed.bot) return false;
    return !t.state.archived || this.loadedArchives.has(t.feed.id);
  }

  private sorted(filter: (t: MockTwt) => boolean): MockTwt[] {
    return [...this.twts.values()]
      .filter((t) => this.visible(t) && filter(t))
      .sort((a, b) => b.createdAt - a.createdAt || (a.hash < b.hash ? 1 : -1));
  }

  private mentionsMe(t: MockTwt): boolean {
    if (t.state.own) return false;
    if (t.raw.includes(` ${this.me.url}>`)) return true;
    const parent = t.parent ? this.twts.get(t.parent) : undefined;
    return !!parent?.state.own;
  }

  /** The conversations someone here takes part in: a reader's pod list shows them whole. */
  private podRoots(): Set<string> {
    const roots = new Set<string>();
    for (const t of this.twts.values()) if (this.feeds.get(t.feed.id)?.local && !t.state.held) roots.add(t.root);
    return roots;
  }

  private inView(view: View, t: MockTwt, podRoots?: Set<string>): boolean {
    if (view !== "bookmarks" && this.threadMutes.has(t.root)) return false;
    switch (view) {
      case "timeline": {
        const sub = this.subs.get(t.feed.id);
        return (sub === "own" || sub === "follow") && !t.state.archived;
      }
      case "unread":
        return !t.state.own && !this.read.has(t.hash) && (["timeline", "mentions", "pod"] as const).some((v) => this.inView(v, t));
      case "mentions":
        return this.mentionsMe(t);
      case "pod":
        return (!!this.feeds.get(t.feed.id)?.local || !!podRoots?.has(t.root)) && !t.state.archived;
      case "bookmarks":
        return this.bookmarks.has(t.hash);
    }
  }

  private paginate<T>(items: T[], key: (t: T) => [number, string], before?: string, limit = 30) {
    let start = 0;
    if (before) {
      const [ms, hash] = before.split(":");
      const at = Number(ms);
      start = items.findIndex((it) => {
        const [c, h] = key(it);
        return c < at || (c === at && h < (hash ?? ""));
      });
      if (start < 0) start = items.length;
    }
    const slice = items.slice(start, start + limit);
    const last = slice[slice.length - 1];
    const next = last && start + limit < items.length ? key(last).join(":") : undefined;
    return { slice, next };
  }

  /** A page of a list; a reader's pod list takes in whoever the people here talk with. */
  list(view: View, before?: string, limit?: number, reader = false): Page<Twt> {
    const roots = reader ? this.podRoots() : undefined;
    const items = this.sorted((t) => this.inView(view, t, roots));
    const { slice, next } = this.paginate(items, (t) => [t.createdAt, t.hash], before, limit);
    const kids = this.kids();
    const page: Page<Twt> = { items: slice.map((t) => this.present(t, kids)), next };
    // As in twtxter, only the timeline says what's new since you left.
    if (!before && view === "timeline") {
      const fresh = items.filter((t) => t.createdAt > this.sessionEnd && !this.read.has(t.hash));
      const after = items.find((t) => t.createdAt <= this.sessionEnd);
      if (fresh.length > 0 && after) page.divider = { afterHash: after.hash, count: fresh.length, hashes: fresh.map((t) => t.hash) };
    }
    return page;
  }

  conversations(before?: string, limit?: number, of: "timeline" | "pod" = "timeline", reader = false): Page<Conversation> {
    const roots = reader ? this.podRoots() : undefined;
    const items = this.sorted((t) => this.inView(of, t, roots));
    const groups = new Map<string, MockTwt[]>();
    for (const t of items) {
      const g = groups.get(t.root) ?? [];
      g.push(t);
      groups.set(t.root, g);
    }
    const kids = this.kids();
    const convs: Conversation[] = [...groups.entries()].map(([root, ts]) => {
      const all = this.sorted((t) => t.root === root || t.hash === root);
      const rootTwt = this.twts.get(root);
      const latest = all.find((t) => t.hash !== root);
      const participants: FeedRef[] = [];
      for (const t of all) {
        if (!participants.some((p) => p.id === t.feed.id)) participants.push(this.ref(t.feed));
      }
      return {
        rootHash: root,
        root: rootTwt ? this.present(rootTwt, kids) : undefined,
        latest: latest ? this.present(latest, kids) : undefined,
        replies: all.filter((t) => t.hash !== root).length,
        unread: all.filter((t) => !this.read.has(t.hash)).length,
        participants: participants.slice(0, 6),
        activeAt: Math.max(...ts.map((t) => t.createdAt)),
      };
    });
    convs.sort((a, b) => b.activeAt - a.activeAt);
    const { slice, next } = this.paginate(convs, (c) => [c.activeAt, c.rootHash], before, limit);
    return { items: slice, next };
  }

  search(q: string, before?: string, dayFirst = true): Search {
    const s = readSearch(q, dayFirst);
    const base = { match: s.match || undefined, dates: s.dates || undefined };
    if (!s.words.length && !s.tags.length && !s.from && !s.dates) return { items: [], ...base };
    // Every word anywhere in the twt, from a word's start, as the pod's
    // full-text search finds them; a #tag only as a tag.
    const text = (t: MockTwt) => t.raw.toLowerCase().split(/[^\p{L}\p{N}]+/u);
    const items = this.sorted((t) => {
      if (s.from && t.feed.nick.toLowerCase() !== s.from) return false;
      if (s.since !== undefined && t.createdAt < s.since) return false;
      if (s.until !== undefined && t.createdAt >= s.until) return false;
      if (s.tags.length) {
        const tags = tagsOf(t.raw);
        if (!s.tags.every((g) => tags.has(g))) return false;
      }
      const ws = s.words.length ? text(t) : [];
      return s.words.every((w) => ws.some((x) => x.startsWith(w)));
    });
    const { slice, next } = this.paginate(items, (t) => [t.createdAt, t.hash], before, 50);
    const kids = this.kids();
    return { items: slice.map((t) => this.present(t, kids)), next, total: before ? undefined : items.length, ...base };
  }

  twt(hash: string): Twt | undefined {
    const t = this.twts.get(hash);
    return t && this.present(t);
  }

  thread(hash: string): Thread {
    const start = this.twts.get(hash);
    const root = start?.root ?? hash;
    const kids = this.kids();
    const nodes: ThreadNode[] = [];
    const seen = new Set<string>();
    const walk = (h: string, parent: string | undefined, depth: number) => {
      seen.add(h);
      const t = this.twts.get(h);
      nodes.push({ hash: h, parent, depth, twt: t && this.visible(t) ? this.present(t, kids) : undefined });
      const children = (kids.get(h) ?? []).filter((k) => !seen.has(k.hash) && this.visible(k)).sort((a, b) => a.createdAt - b.createdAt);
      for (const k of children) walk(k.hash, h, depth + 1);
    };
    walk(root, undefined, 0);
    return {
      root,
      nodes,
      size: nodes.filter((n) => n.twt).length,
      forked: nodes.some((n) => n.depth > 1),
      muted: this.threadMutes.has(root),
    };
  }

  replyPrefill(hash: string, branch: boolean): ReplyPrefill | undefined {
    const t = this.twts.get(hash);
    return t && (branch ? t.branchReply : t.reply);
  }

  // Writing.

  private resolve = (nick: string, url: string): FeedRef | undefined => {
    for (const f of this.feeds.values()) if (norm(f.url) === norm(url)) return this.ref(f);
    for (const f of this.feeds.values()) if (nick && f.nick === nick) return this.ref(f);
    return undefined;
  };

  private expandMentions(text: string, picked: Record<string, string> = {}): string {
    return text.replace(/(^|[\s(])@([A-Za-z0-9_.-]+)(?![\w<@])/g, (all, pre: string, nick: string) => {
      const url =
        picked[nick] ??
        [...this.feeds.values()]
          .filter((f) => f.nick === nick)
          .map((f) => f.url)
          .at(0);
      const unique = [...this.feeds.values()].filter((f) => f.nick === nick).length === 1;
      return url && (picked[nick] || unique) ? `${pre}@<${nick} ${url}>` : all;
    });
  }

  write(raw: string, body: string, opts: { parent?: string; root?: string; to?: FeedRef[]; at?: number; feed?: Feed }) {
    const feed = opts.feed ?? this.me;
    const own = feed.id === this.me.id;
    const blocks = this.sized(toBlocks(body, this.resolve));
    const hash = randomHash();
    const at = opts.at ?? Date.now();
    const t: MockTwt = {
      hash,
      hashVersion: 2,
      feed: this.ref(feed),
      createdAt: at,
      tsRaw: tsRaw(at),
      subject: opts.parent ? { hash: opts.parent } : undefined,
      root: opts.root ?? hash,
      parent: opts.parent,
      to: opts.to,
      body: blocks,
      snippet: snippetOf(blocks.filter((b) => b.t !== "quote")),
      raw,
      replyCount: 0,
      state: { read: own, bookmarked: false, dim: false, own, present: true, archived: false },
      // core.ReplyText: a reply in conversation keeps this twt's subject.
      reply: { prefix: `(#${opts.parent ?? hash}) ` },
      branchReply: { prefix: `(#${hash}) ` },
    };
    if (!own) {
      t.reply.prefix += `@<${feed.nick} ${feed.url}> `;
      t.branchReply.prefix += `@<${feed.nick} ${feed.url}> `;
    }
    // core.ReplyQuote: answering a reply quotes it.
    if (opts.parent) {
      const lines = body
        .split(LS)
        .filter((l) => l.trim() && !l.startsWith(">"))
        .slice(0, 2);
      if (lines.length) t.reply.quote = `> ${lines.join("\n> ")}\n\n`;
    }
    this.twts.set(hash, t);
    if (own) this.read.add(hash);
    return t;
  }

  async upload(file: File): Promise<Upload> {
    const { width, height } = await createImageBitmap(file).catch(() => ({ width: 0, height: 0 }));
    // The pod re-encodes WebP as JPEG (Go has no WebP encoder).
    const ext = file.type === "image/png" ? "png" : file.type === "image/gif" ? "gif" : "jpg";
    const id = randomHash() + randomHash();
    // Without a service worker nothing answers an <img> asking for /media,
    // so the twt points at the file itself.
    const url = "serviceWorker" in navigator ? `${location.origin}/media/${id}.${ext}` : URL.createObjectURL(file);
    const u = { id, url, type: ext === "jpg" ? "image/jpeg" : `image/${ext}`, width, height };
    this.uploads.set(id, { ...u, blob: file });
    return u;
  }

  /** Gives the pod's own uploads in blocks their size, as the pod does. */
  private sized(blocks: Block[]): Block[] {
    const bySrc = new Map([...this.uploads.values()].map((u) => [u.url, u]));
    const each = (ins: Inline[]) => {
      for (const i of ins) {
        const u = i.t === "img" ? bySrc.get(i.orig) : undefined;
        if (u && i.t === "img") Object.assign(i, { width: u.width, height: u.height });
      }
    };
    for (const b of blocks) {
      if (b.t === "p") each(b.c);
      if (b.t === "ul") for (const it of b.items) each(it);
      if (b.t === "quote") this.sized(b.b);
    }
    return blocks;
  }

  /** Sets or removes the viewer's avatar: on their feed and in the session. */
  setAvatar(file: File | null) {
    const url = file ? URL.createObjectURL(file) : "";
    this.me.avatar = url;
    this.snap.user.feed.avatar = url;
  }

  media(name: string): (Upload & { blob: Blob }) | undefined {
    return this.uploads.get(name.replace(/\.\w+$/, ""));
  }

  /** The images' Markdown lines, or why they can't be attached. */
  imageLines(req: PostRequest): string[] | string {
    const imgs = req.images ?? [];
    if (imgs.length > MaxImagesPerTwt) return `A twt can carry up to ${MaxImagesPerTwt} images`;
    const lines: string[] = [];
    for (const i of imgs) {
      const u = this.uploads.get(i.uploadId);
      if (!u) return "One of the images is no longer on the pod. Remove it and attach it again.";
      lines.push(imageLine(i.alt ?? "", u.url));
    }
    return lines;
  }

  post(req: PostRequest): Twt {
    let prefix = "";
    let parent: string | undefined;
    let root: string | undefined;
    let to: FeedRef[] | undefined;
    if (req.replyTo) {
      const x = this.twts.get(req.replyTo);
      if (x) {
        const pf = req.branch ? x.branchReply : x.reply;
        prefix = pf.prefix;
        parent = req.branch ? x.hash : (x.subject?.hash ?? x.hash);
        root = x.root;
        if (!x.state.own) to = [this.ref(x.feed)];
      }
    }
    const typed = this.expandMentions(req.text, req.picked).replace(/\r?\n/g, LS).trim();
    const images = this.imageLines(req);
    const text = [typed, ...(Array.isArray(images) ? images : [])].filter(Boolean).join(LS);
    const quote = (req.quote ?? "").trim().replace(/\r?\n/g, LS);
    let body = quote ? `${quote}${LS}${LS}${text}` : text;
    const head = prefix.trimEnd();
    // A body that starts with a quote, kept or typed, goes on the next line,
    // after ", re:" when a mention comes before it.
    let raw = prefix && body.startsWith(">") ? `${head}${head.endsWith(">") ? ", re:" : ""}${LS}${body}` : `${prefix}${body}`;
    // The composer's text starts with its mentions: only the subject is added.
    const subject = req.whole ? /^\(#[a-z0-9]+\)/.exec(prefix)?.[0] : undefined;
    if (subject) ({ raw, body, to } = this.address(subject, text, quote));
    const t = this.write(raw, body, { parent, root, to });
    if (this.settings.holdSeconds > 0) {
      this.holdUntil = Date.now() + this.settings.holdSeconds * 1000;
      for (const h of this.held()) h.state.held = { releaseAt: this.holdUntil };
      t.state.held = { releaseAt: this.holdUntil };
      this.scheduleRelease();
    }
    this.emitHold();
    if (parent) this.emit("twt.updated", { hash: parent, root: root ?? parent });
    return this.present(t);
  }

  /**
   * A reply's text after its subject, as the pod lays it out (twtxt.JoinEdit):
   * the mentions it starts with address it, and a quote, kept or typed, goes
   * after them on a line of its own, after ", re:". Its body is the rest.
   */
  private address(subject: string, text: string, quote = "") {
    const lead = /^(?:@<[^>]+>(?=\s|$)[ \t]*)*/u.exec(text)?.[0] ?? "";
    let body = text.slice(lead.length).replace(/^\s+(?=>)/u, "");
    if (quote) body = `${quote}${LS}${LS}${body.trimStart()}`;
    const head = `${subject} ${lead}`.trimEnd();
    const raw = body.startsWith(">") ? `${head}${head.endsWith(">") ? ", re:" : ""}${LS}${body}` : `${subject} ${text}`;
    const to = [...lead.matchAll(/@<(\S+) ([^>]+)>/gu)].flatMap(([, nick = "", url = ""]) => this.resolve(nick, url) ?? []);
    return { raw, body: body.trimStart(), to: to.length ? to : undefined };
  }

  edit(hash: string, text: string, picked?: Record<string, string>): Twt | undefined {
    const t = this.twts.get(hash);
    if (!t?.state.own) return undefined;
    const body = this.expandMentions(text, picked).replace(/\r?\n/g, LS);
    // The box held all but the subject.
    const subject = /^\(#[a-z0-9]+\)/.exec(t.raw)?.[0];
    let rest = body;
    if (!subject) t.raw = body;
    else ({ raw: t.raw, body: rest, to: t.to } = this.address(subject, body));
    t.body = this.sized(toBlocks(rest.trimStart(), this.resolve));
    t.snippet = snippetOf(t.body.filter((b) => b.t !== "quote"));
    if (t.state.held) {
      this.holdUntil = Date.now() + this.settings.holdSeconds * 1000;
      for (const h of this.held()) h.state.held = { releaseAt: this.holdUntil };
      this.scheduleRelease();
      this.emitHold();
    }
    this.emit("twt.updated", { hash, root: t.root, twt: this.present(t) });
    return this.present(t);
  }

  remove(hash: string): boolean {
    const t = this.twts.get(hash);
    if (!t?.state.own) return false;
    this.twts.delete(hash);
    this.emit("twt.deleted", { hash, root: t.root });
    if (t.state.held) this.emitHold();
    return true;
  }

  held(): MockTwt[] {
    return [...this.twts.values()].filter((t) => t.state.held);
  }

  private emitHold() {
    const pending = this.held().length;
    this.emit("hold", { pending, until: pending ? this.holdUntil : 0 });
  }

  private scheduleRelease() {
    clearTimeout(this.holdTimer);
    const wait = this.holdUntil - Date.now();
    this.holdTimer = setTimeout(() => this.release(), Math.max(0, wait));
  }

  release() {
    clearTimeout(this.holdTimer);
    const held = this.held();
    for (const t of held) {
      t.state.held = undefined;
      this.emit("twt.updated", { hash: t.hash, root: t.root, twt: this.present(t) });
    }
    this.holdUntil = 0;
    this.emitHold();
    return held.length;
  }

  setRead(hashes: string[], read: boolean) {
    for (const h of hashes) {
      if (read) this.read.add(h);
      else this.read.delete(h);
    }
    this.emit("read", { hashes, read });
    this.emit("counts", this.counts());
  }

  /** What POST /api/read does: how many twts it changed. */
  markRead({ view, feedId, hash, hashes = [], unread }: ReadRequest) {
    const named = new Set(hashes);
    const root = hash && (this.twts.get(hash)?.root ?? hash);
    const roots = new Set(view === "conversations" ? this.sorted((t) => this.inView("timeline", t)).map((t) => t.root) : [root]);
    const covers = (t: MockTwt) => {
      switch (view) {
        case undefined:
          return named.has(t.hash);
        case "conversations":
        case "thread":
          return roots.has(t.root);
        case "feed":
          return t.feed.id === feedId;
        default:
          return this.inView(view as View, t);
      }
    };
    const changed = this.sorted((t) => covers(t) && this.read.has(t.hash) === !!unread).map((t) => t.hash);
    this.setRead(changed, !unread);
    return changed.length;
  }

  setBookmark(hash: string, on: boolean) {
    if (on) this.bookmarks.add(hash);
    else this.bookmarks.delete(hash);
  }

  counts(): Counts {
    const unread = (v: View) => this.sorted((t) => this.inView(v, t) && !this.read.has(t.hash)).length;
    const certs = new Set([...this.feeds.values()].flatMap((f) => (f.cert ? [f.cert.server] : []))).size;
    return {
      timeline: unread("timeline"),
      unread: unread("unread"),
      mentions: unread("mentions"),
      pod: unread("pod"),
      admin: certs || undefined,
    };
  }

  // Feeds.

  feed(id: number): Feed | undefined {
    const f = this.feeds.get(id);
    if (!f) return undefined;
    const followsYou = (this.snap.feedFollows[String(id)] ?? []).includes(this.me.id);
    return { ...f, ...this.ref(f), followsYou };
  }

  feedTwts(id: number, before?: string, archive = false): Page<Twt> {
    if (archive) this.loadedArchives.add(id);
    const items = this.sorted((t) => t.feed.id === id && !!t.state.archived === archive);
    const { slice, next } = this.paginate(items, (t) => [t.createdAt, t.hash], before);
    const kids = this.kids();
    return { items: slice.map((t) => this.present(t, kids)), next };
  }

  card(id: number): Card | undefined {
    const feed = this.feed(id);
    if (!feed) return undefined;
    const latest = this.sorted((t) => t.feed.id === id && !t.state.archived)[0];
    return { feed, latest: latest && this.present(latest) };
  }

  following(): FollowItem[] {
    return [...this.feeds.values()]
      .filter((f) => this.subs.get(f.id) === "follow")
      .map((f) => {
        const ts = this.sorted((t) => t.feed.id === f.id && !t.state.archived);
        return {
          feed: this.ref(f),
          status: f.status,
          unread: ts.filter((t) => !this.read.has(t.hash)).length,
          lastTwtAt: ts[0]?.createdAt,
          attention: f.status === "ok" && f.error ? "redirect" : undefined,
        };
      })
      .sort((a, b) => (b.lastTwtAt ?? 0) - (a.lastTwtAt ?? 0));
  }

  private seenFollowers = false;

  /**
   * The feeds whose follow lines name ada's, the first of them new, two
   * only requests named, and the people here who follow her privately.
   * ?scenario=alone: no one does.
   */
  followers(): Followers {
    if (new URLSearchParams(globalThis.location?.search ?? "").get("scenario") === "alone") return { items: [], private: 0 };
    const day = 86_400_000;
    const unknown = (nick: string, host: string, colorSeed: number): FeedRef => ({
      id: 0,
      url: `https://${host}/twtxt.txt`,
      nick,
      handle: host,
      ambiguous: false,
      avatar: "",
      colorSeed,
      local: false,
    });
    const named = [...this.feeds.values()].filter((f) => (this.snap.feedFollows[String(f.id)] ?? []).includes(this.me.id));
    const confirmed: Follower[] = named.map((f, i) => ({
      feed: this.ref(f),
      confirmed: true,
      since: i < 3 ? Date.now() - (i * 9 + 0.1) * day : undefined,
      new: i === 0 && !this.seenFollowers,
    }));
    const items: Follower[] = [
      ...confirmed.slice(0, 1),
      { feed: unknown("wren", "wren.example", 2_418_113), confirmed: false, since: Date.now() - 0.2 * day, new: !this.seenFollowers },
      ...confirmed.slice(1),
      { feed: unknown("someone-with-a-long-nick", "a-rather-long-hostname.pods.example", 90_210_777), confirmed: false },
    ];
    return { items, private: Math.max(0, this.me.followers - named.length) };
  }

  followersSeen() {
    this.seenFollowers = true;
  }

  discover(): Suggestion[] {
    return this.snap.suggestions
      .filter((s) => !s.feed.id || this.subs.get(s.feed.id) !== "follow")
      .map((s) => ({ ...s, feed: s.feed.id ? this.ref(this.feeds.get(s.feed.id) ?? s.feed) : s.feed }));
  }

  follow(req: FollowRequest): FeedRef {
    let f = [...this.feeds.values()].find((x) => norm(x.url) === norm(req.url));
    if (!f) {
      const sg = this.snap.suggestions.find((s) => norm(s.feed.url) === norm(req.url));
      const id = this.nextFeedId++;
      const host = req.url.replace(/^\w+:\/\//, "").split(/[/:]/)[0] ?? req.url;
      f = {
        ...(sg?.feed ?? { url: req.url, nick: req.nick || host, handle: host, ambiguous: false, avatar: "", colorSeed: 0, local: false }),
        id,
        following: 0,
        followers: 1,
        twts: 0,
        status: "ok",
        hasArchive: false,
        followsYou: false,
      };
      this.feeds.set(id, f);
    }
    this.subs.set(f.id, "follow");
    if (req.nick) this.names.set(f.id, req.nick);
    this.emit("counts", this.counts());
    return this.ref(f);
  }

  rename(id: number, name: string): FeedRef | undefined {
    const f = this.feeds.get(id);
    if (!f || this.subs.get(id) !== "follow") return undefined;
    this.names.set(id, name.trim().split(/\s+/).join("_"));
    return this.ref(f);
  }

  unfollow(id: number) {
    this.subs.set(id, "");
    this.names.delete(id);
    this.emit("counts", this.counts());
  }

  mute(id: number, on: boolean) {
    if (on) this.mutes.add(id);
    else this.mutes.delete(id);
  }

  // Filters and mutes.

  addFilter(req: FilterRequest): Filter | string {
    const value = req.kind === "keyword" ? req.value.trim().split(/\s+/).join(" ") : req.value.trim();
    if (!value) return "Enter a word or a pattern.";
    let test: (text: string) => boolean;
    if (req.kind === "regex") {
      // Go's (?i) is a flag in JavaScript.
      const ci = value.startsWith("(?i)");
      try {
        const re = new RegExp(ci ? value.slice(4) : value, ci ? "i" : "");
        test = (t) => re.test(t);
      } catch (e) {
        return `That isn't a regular expression: ${(e as Error).message.replace(/^Invalid regular expression: \/.*\/\w*: /, "").toLowerCase()}.`;
      }
    } else {
      test = (t) => t.toLowerCase().includes(value.toLowerCase());
    }
    if (this.filters.some((f) => f.kind === req.kind && f.value === value)) return "You already have this filter.";
    const f: Filter = { id: this.nextFilterId++, kind: req.kind, value, action: req.action || "hide", createdAt: Date.now() };
    this.filters.push(f);
    this.compiled.set(f.id, test);
    if (f.action === "hide") {
      for (const t of this.twts.values()) if (!t.state.own && test(t.raw)) this.read.add(t.hash);
      this.emit("counts", this.counts());
    }
    return f;
  }

  deleteFilter(id: number): boolean {
    const n = this.filters.length;
    this.filters = this.filters.filter((f) => f.id !== id);
    this.compiled.delete(id);
    return this.filters.length < n;
  }

  muteThread(hash: string, on: boolean) {
    const root = this.twts.get(hash)?.root ?? hash;
    if (on) this.threadMutes.set(root, Date.now());
    else this.threadMutes.delete(root);
    this.emit("counts", this.counts());
  }

  mutesList(): Mutes {
    return {
      feeds: [...this.mutes].flatMap((id) => {
        const f = this.feeds.get(id);
        return f ? [this.ref(f)] : [];
      }),
      threads: [...this.threadMutes.entries()]
        .sort((a, b) => b[1] - a[1])
        .map(([root, mutedAt]) => {
          const t = this.twts.get(root);
          return { root, mutedAt, twt: t && this.present(t) };
        }),
    };
  }

  /** Opens a feed by its address: a known one, or a peek at a new one. */
  lookup(url: string): Feed {
    const known = [...this.feeds.values()].find((f) => norm(f.url) === norm(url));
    if (known) return this.feed(known.id) as Feed;
    const host = url.replace(/^\w+:\/\//, "").split(/[/:]/)[0] ?? url;
    const f: Feed = {
      id: this.nextFeedId++,
      url,
      nick: host.split(".")[0] || host,
      handle: host,
      ambiguous: false,
      avatar: "",
      colorSeed: [...url].reduce((h, c) => Math.imul(h ^ c.charCodeAt(0), 16777619) >>> 0, 2166136261),
      local: false,
      following: 0,
      followers: 0,
      twts: 0,
      status: "ok",
      hasArchive: false,
      followsYou: false,
    };
    this.feeds.set(f.id, f);
    this.subs.set(f.id, "");
    return this.feed(f.id) as Feed;
  }

  decideCert(server: string, trust: boolean): boolean {
    const f = [...this.feeds.values()].find((x) => x.cert?.server === server);
    if (!f) return false;
    f.cert = undefined;
    if (trust) f.status = "ok";
    return true;
  }

  /** An admin checks a failing feed now: a server that refused the pod lets it in again; a gone feed stays gone. */
  checkNow(id: number): Feed | undefined {
    const f = this.feeds.get(id);
    if (!f) return undefined;
    if (f.status === "error") {
      f.status = "ok";
      f.error = undefined;
    }
    f.lastFetch = Date.now();
    return this.feed(id);
  }

  allFeeds(): Feed[] {
    return [...this.feeds.values()];
  }

  /** The feed of the person on the pod with this nick. */
  localFeed(nick: string): Feed | undefined {
    return [...this.feeds.values()].find((f) => f.local && f.nick === nick);
  }

  nicks(q: string): FeedRef[] {
    const needle = q.toLowerCase();
    return [...this.feeds.values()]
      .filter((f) => f.nick.toLowerCase().startsWith(needle) && f.id !== this.me.id)
      .sort((a, b) => {
        const fa = this.subs.get(a.id) === "follow" ? 0 : 1;
        const fb = this.subs.get(b.id) === "follow" ? 0 : 1;
        return fa - fb || a.nick.localeCompare(b.nick);
      })
      .slice(0, 8)
      .map((f) => this.ref(f));
  }

  updateSettings(patch: Partial<Settings>): Settings {
    this.settings = { ...this.settings, ...patch };
    try {
      localStorage.setItem(SETTINGS_KEY, JSON.stringify(this.settings));
    } catch {}
    return this.settings;
  }

  // Simulated arrivals for the prototype: a few twts trickle in.

  private script = [
    { nick: "juniper", text: "The bread is out of the oven. The whole pod should smell it from here 🍞" },
    { nick: "movq", replyTo: "Hot take:", text: "And `wget` when you're feeling fancy." },
    { nick: "tomas", text: "@<ada {me}> count me in for the reading group, if it happens. I have a list." },
    { nick: "lin", text: "Rain on the capsule roof tonight. Writing by lamplight, publishing by morning." },
    {
      nick: "oskar",
      replyTo: "Wrote a tiny shell script",
      text: "Update: it now handles multi-line notes. The trick is U+2028, naturally.",
    },
    { nick: "mika", text: "Moved my feed onto the pod. The closet Pi is officially a mirror now. Thanks, everyone! #selfhosting" },
  ];
  private scriptAt = 0;

  arrive(): MockTwt | undefined {
    const next = this.script[this.scriptAt++];
    if (!next) return undefined;
    const feed = [...this.feeds.values()].find((f) => f.nick === next.nick);
    if (!feed) return undefined;
    const text = next.text.replace("{me}", this.me.url);
    let raw = text;
    let parent: string | undefined;
    let root: string | undefined;
    let to: FeedRef[] | undefined;
    if (next.replyTo) {
      const target = [...this.twts.values()].find((t) => t.snippet.startsWith(next.replyTo as string));
      if (target) {
        parent = target.subject?.hash ?? target.hash;
        root = target.root;
        raw = `(#${parent}) @<${target.feed.nick} ${target.feed.url}> ${text}`;
        to = [this.ref(target.feed)];
      }
    }
    const t = this.write(raw, text, { parent, root, to, feed });
    const views = ["timeline", "unread"];
    if (this.mentionsMe(t)) views.push("mentions");
    if (feed.local) views.push("pod");
    this.emit("twts.new", { count: 1, feedIds: [feed.id], views });
    if (this.mentionsMe(t)) this.emit("mention", { ...this.present(t), reply: !!(parent && this.twts.get(parent)?.state.own) });
    if (parent) this.emit("twt.updated", { hash: parent, root: root ?? parent });
    this.emit("counts", this.counts());
    return t;
  }
}

export const db = new MockDB();
