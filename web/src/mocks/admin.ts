import { HttpResponse, http } from "msw";
import type {
  AdminDomain,
  AdminHook,
  AdminStats,
  AdminUser,
  AdminUserChange,
  ArchiveSettings,
  CertReview,
  FailingFeed,
  Invite,
  OpenReadingRequest,
  PodDescriptionRequest,
  Problem,
  ResetRequest,
  WordmarkRequest,
} from "@/api/types.gen";
import { myInvites, pod, setDescription, setOpen, setWordmark, withdrawMine } from "./account";
import { db } from "./db";
import { droppedPodDomain, podDomains, usesPodDomain } from "./feed";

/** The admin pages over a made-up pod: the snapshot's local feeds as its people. */

const problem = (status: number, code: string, title: string, detail?: string, fields?: Record<string, string>) =>
  HttpResponse.json<Problem>(
    { type: "about:blank", title, status, code, detail, fields },
    { status, headers: { "Content-Type": "application/problem+json" } },
  );

const MIN = 60_000;
const HOUR = 60 * MIN;
const DAY = 24 * HOUR;
const start = Date.now();

type Person = Omit<AdminUser, "feed" | "id"> & { feedNick: string };
const people: Person[] = [
  {
    nick: "ada",
    feedNick: "ada",
    isAdmin: true,
    inviteQuota: -1,
    disabled: false,
    createdAt: start - 210 * DAY,
    seenAt: start,
    twts: 184,
    following: 14,
    passkeys: 2,
  },
  {
    nick: "juniper",
    feedNick: "juniper",
    isAdmin: false,
    inviteQuota: 2,
    disabled: false,
    invitedBy: "ada",
    createdAt: start - 160 * DAY,
    seenAt: start - 3 * HOUR,
    twts: 97,
    following: 22,
    passkeys: 1,
  },
  {
    nick: "oskar",
    feedNick: "oskar",
    isAdmin: false,
    inviteQuota: 0,
    disabled: false,
    invitedBy: "juniper",
    createdAt: start - 64 * DAY,
    seenAt: start - 2 * DAY,
    twts: 41,
    following: 9,
    passkeys: 0,
  },
  {
    nick: "mika",
    feedNick: "mika",
    isAdmin: false,
    inviteQuota: 0,
    disabled: false,
    invitedBy: "ada",
    createdAt: start - 30 * DAY,
    seenAt: start - 40 * MIN,
    twts: 12,
    following: 31,
    passkeys: 0,
  },
  {
    nick: "wren",
    feedNick: "wren",
    isAdmin: false,
    inviteQuota: 0,
    disabled: true,
    invitedBy: "ada",
    createdAt: start - 120 * DAY,
    twts: 6,
    following: 3,
    passkeys: 0,
  },
];

const user = (p: Person, i: number): AdminUser => {
  const f = db.localFeed(p.feedNick);
  const { feedNick: _, ...rest } = p;
  return { ...rest, id: i + 1, feed: f ? db.ref(f) : db.ref(db.me) };
};

/** Deleted people, by id: ids stay put, as the pod's never come back. */
const deleted = new Set<number>();
const users = () => people.flatMap((p, i) => (deleted.has(i + 1) ? [] : [user(p, i)]));
const person = (id: unknown) => (deleted.has(Number(id)) ? undefined : people[Number(id) - 1]);

let others: Invite[] = [
  { id: 103, status: "open", by: "juniper", createdAt: start - 2 * DAY, expiresAt: start + 5 * DAY },
  {
    id: 102,
    status: "used",
    by: "juniper",
    createdAt: start - 65 * DAY,
    expiresAt: start - 58 * DAY,
    usedBy: "oskar",
    usedAt: start - 64 * DAY,
  },
  { id: 101, status: "expired", by: "juniper", createdAt: start - 90 * DAY, expiresAt: start - 83 * DAY },
];

let domains: AdminDomain[] = [
  {
    host: "notes.juniper.example",
    owner: "juniper",
    feedUrl: "https://notes.juniper.example/twtxt.txt",
    verifiedAt: start - 20 * DAY,
    createdAt: start - 21 * DAY,
  },
  { host: "oskar.example", owner: "oskar", feedUrl: "https://oskar.example/twtxt.txt", createdAt: start - HOUR },
];

const hook: AdminHook = {
  command: "/usr/local/bin/mirror-feed --to mirror.example",
  timeoutMs: 30_000,
  runs: [
    { id: 4, nick: "mika", action: "publish", startedAt: start - 40 * MIN, durationMs: 412, ok: true, output: "sent 2.1 KB\n" },
    {
      id: 3,
      nick: "ada",
      action: "publish",
      startedAt: start - 3 * HOUR,
      durationMs: 30_000,
      ok: false,
      output: "ssh: connect to host mirror.example port 22: Connection timed out\nkilled after 30s\n",
    },
    { id: 2, nick: "juniper", action: "publish", startedAt: start - 5 * HOUR, durationMs: 388, ok: true, output: "sent 9.8 KB\n" },
    { id: 1, nick: "ada", action: "archive", startedAt: start - 2 * DAY, durationMs: 1204, ok: true, output: "sent 61.0 KB\n" },
  ],
};

const certs = (): CertReview[] => db.allFeeds().flatMap((f) => (f.cert ? [{ ...f.cert, feeds: [f.url] }] : []));

const failing = (): FailingFeed[] =>
  db
    .allFeeds()
    .filter((f) => !f.local && ["error", "gone", "cert_changed"].includes(f.status ?? ""))
    .map((f, i) => ({
      id: f.id,
      url: f.url,
      nick: f.nick,
      status: f.status ?? "error",
      error:
        f.status === "gone"
          ? "410 Gone: the feed was taken down"
          : f.status === "cert_changed"
            ? "The server presents a different certificate"
            : (f.error ?? ""),
      failures: 6 + i,
      lastFetch: start - 20 * MIN,
      readers: 1 + i,
    }));

const allInvites = (): Invite[] => [...myInvites().map((i) => ({ ...i, by: "ada" })), ...others];

let archives: ArchiveSettings = { on: true, past: 1000, keep: 100 };

export const adminHandlers = [
  http.get("/api/admin/archives", () => HttpResponse.json(archives)),
  http.put("/api/admin/archives", async ({ request }) => {
    const a = (await request.json()) as ArchiveSettings;
    const fields: Record<string, string> = {};
    if (a.past < 10) fields.past = "At least 10.";
    if (a.keep < 1) fields.keep = "At least 1.";
    else if (a.keep >= a.past) fields.keep = "Fewer than the number to archive past.";
    if (Object.keys(fields).length) return problem(422, "bad_archives", "Those numbers don't work", undefined, fields);
    archives = a;
    return HttpResponse.json(archives);
  }),
  http.put("/api/admin/reading", async ({ request }) => {
    setOpen(((await request.json()) as OpenReadingRequest).open);
    return HttpResponse.json(pod());
  }),
  http.put("/api/admin/description", async ({ request }) => {
    const d = ((await request.json()) as PodDescriptionRequest).description.split(/\s+/).filter(Boolean).join(" ");
    if ([...d].length > 300) {
      return HttpResponse.json(
        {
          type: "about:blank",
          title: "Too long",
          status: 422,
          code: "too_long",
          detail: "A description up to 300 characters.",
          fields: { description: "Up to 300 characters." },
        },
        { status: 422 },
      );
    }
    setDescription(d);
    return HttpResponse.json(pod());
  }),
  http.put("/api/admin/wordmark", async ({ request }) => {
    const w = ((await request.json()) as WordmarkRequest).wordmark.split(/\s+/).filter(Boolean).join(" ");
    if ([...w].length > 16) {
      return problem(422, "too_long", "Too long", "A wordmark up to 16 characters.", { wordmark: "Up to 16 characters." });
    }
    setWordmark(w);
    return HttpResponse.json(pod());
  }),
  http.get("/api/admin/stats", () => {
    const all = users();
    return HttpResponse.json<AdminStats>({
      version: "prototype",
      startedAt: start - 3 * DAY - 4 * HOUR,
      people: all.filter((u) => !u.disabled).length,
      admins: all.filter((u) => u.isAdmin && !u.disabled).length,
      disabled: all.filter((u) => u.disabled).length,
      openInvites: allInvites().filter((i) => i.status === "open").length,
      feeds: db.allFeeds().filter((f) => !f.local).length,
      failing: failing().length,
      twts: 51_204,
      localTwts: all.reduce((n, u) => n + u.twts, 0),
      databaseBytes: 48.2 * 1024 * 1024,
      mediaBytes: 12.6 * 1024 * 1024,
      cacheBytes: 231 * 1024 * 1024,
      pendingCerts: certs().length,
      syncMs: 5 * MIN,
    });
  }),
  http.get("/api/admin/users", () => HttpResponse.json(users())),
  http.patch("/api/admin/users/:id", async ({ params, request }) => {
    const i = Number(params.id) - 1;
    const p = person(params.id);
    if (!p) return problem(404, "not_found", "No such account");
    const c = (await request.json()) as AdminUserChange;
    if (i === 0 && (c.admin === false || c.disabled === true)) {
      return problem(409, "yourself", "Not your own account", "Another admin can do that for you, so the pod always has one.");
    }
    if (c.admin === true && !p.isAdmin && p.disabled) return problem(409, "disabled", "The account is disabled", "Enable it first.");
    if (c.inviteQuota !== undefined && (c.inviteQuota < 0 || c.inviteQuota > 1000 || !Number.isInteger(c.inviteQuota))) {
      return problem(422, "invalid", "Check the form", undefined, { inviteQuota: "From 0 to 1000." });
    }
    if (c.admin !== undefined) {
      p.isAdmin = c.admin;
      p.inviteQuota = c.admin ? -1 : 0;
    }
    if (c.inviteQuota !== undefined) p.inviteQuota = c.inviteQuota;
    if (c.disabled !== undefined) {
      p.disabled = c.disabled;
      if (c.disabled) p.seenAt = undefined;
    }
    return HttpResponse.json(user(p, i));
  }),
  http.delete("/api/admin/users/:id", ({ params }) => {
    const p = person(params.id);
    if (!p) return problem(404, "not_found", "No such account");
    if (!p.disabled) return problem(409, "not_disabled", "Disable the account first", "Only a disabled account can be deleted.");
    deleted.add(Number(params.id));
    return new HttpResponse(null, { status: 204 });
  }),
  http.post("/api/admin/users/:id/reset", ({ params }) => {
    const p = person(params.id);
    if (!p) return problem(404, "not_found", "No such account");
    if (p.disabled) return problem(409, "disabled", "The account is disabled", "Enable it first.");
    return HttpResponse.json({ url: `${location.origin}/reset#token=demo-${p.nick}`, expiresAt: Date.now() + DAY }, { status: 201 });
  }),
  http.get("/api/admin/invites", () => HttpResponse.json(allInvites())),
  http.delete("/api/admin/invites/:id", ({ params }) => {
    const id = Number(params.id);
    if (withdrawMine(id)) return new HttpResponse(null, { status: 204 });
    if (!others.some((i) => i.id === id && i.status === "open")) {
      return problem(404, "not_found", "No such invite", "That invite is used, expired or already withdrawn.");
    }
    others = others.map((i) => (i.id === id ? { ...i, status: "revoked" } : i));
    return new HttpResponse(null, { status: 204 });
  }),
  http.get("/api/admin/certs", () => HttpResponse.json(certs())),
  http.get("/api/admin/feeds", () => HttpResponse.json(failing())),
  http.post("/api/admin/feeds/:id/fetch", async ({ params }) => {
    await new Promise((r) => setTimeout(r, 700)); // a fetch takes a moment
    const f = db.feed(Number(params.id));
    if (!f) return problem(404, "not_found", "No such feed");
    if (f.local) return problem(422, "local_feed", "That feed is on this pod", "The pod has its own feeds without fetching them.");
    if (f.status === "cert_changed") {
      return problem(409, "cert_changed", "Its certificate is waiting for review", "Trust it or keep the old one first.");
    }
    return HttpResponse.json(db.checkNow(f.id));
  }),
  http.get("/api/admin/domains", () =>
    HttpResponse.json(
      [
        ...domains,
        ...[...podDomains].map(
          ([host, p]): AdminDomain => ({
            host,
            owner: "",
            feedUrl: "",
            pod: true,
            users: p.users + (usesPodDomain(host) ? 1 : 0),
            createdAt: p.createdAt,
          }),
        ),
      ].sort((a, b) => a.host.localeCompare(b.host)),
    ),
  ),
  http.post("/api/admin/domains", async ({ request }) => {
    const host = String(((await request.json()) as { host?: string }).host ?? "")
      .trim()
      .toLowerCase()
      .replace(/\.$/, "");
    if (!/^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$/.test(host) || /^[\d.]+$/.test(host))
      return problem(422, "bad_host", "That isn't a domain name", undefined, { host: "Enter a domain such as example.com." });
    const own = domains.find((x) => x.host === host);
    if (own || podDomains.has(host))
      return problem(409, "domain_taken", "That domain is already on this pod", undefined, {
        host: own
          ? `It's ${own.owner}'s own domain. Remove it first, here or in their settings.`
          : "It's one of the pod's domains already.",
      });
    podDomains.set(host, { createdAt: Date.now(), users: 0 });
    const added: AdminDomain = { host, owner: "", feedUrl: "", pod: true, createdAt: Date.now() };
    return HttpResponse.json(added, { status: 201 });
  }),
  http.post("/api/admin/domains/:host/verify", ({ params }) => {
    const d = domains.find((x) => x.host === params.host);
    if (!d) return problem(404, "not_found", "No such domain");
    d.verifiedAt ??= Date.now();
    return HttpResponse.json(d);
  }),
  http.delete("/api/admin/domains/:host", ({ params }) => {
    const host = String(params.host);
    if (podDomains.delete(host)) {
      droppedPodDomain(host);
      return new HttpResponse(null, { status: 204 });
    }
    if (!domains.some((x) => x.host === params.host)) return problem(404, "not_found", "No such domain");
    domains = domains.filter((x) => x.host !== params.host);
    return new HttpResponse(null, { status: 204 });
  }),
  http.get("/api/admin/hook", () => HttpResponse.json(hook)),

  // The reset link's page: the prototype shows it, but can't change a password.
  http.post("/api/reset/check", async ({ request }) => {
    const { token } = (await request.json()) as ResetRequest;
    const p = people.find((x) => token === `demo-${x.nick}` && !x.disabled);
    return p
      ? HttpResponse.json({ nick: p.nick })
      : problem(
          404,
          "reset_invalid",
          "This link doesn't work",
          "It's been used, it's more than a day old, or a newer one replaced it. Ask an admin for another.",
        );
  }),
  http.post("/api/reset", async ({ request }) => {
    const { password } = (await request.json()) as ResetRequest;
    if ([...(password ?? "")].length < 10)
      return problem(422, "invalid", "Check the form", undefined, { password: "Use at least 10 characters." });
    return problem(501, "prototype", "The prototype can't change passwords");
  }),
];
