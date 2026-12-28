import { delay, HttpResponse, http, sse } from "msw";
import type {
  CertDecision,
  ConnectDecision,
  ConnectPending,
  EditRequest,
  FilterRequest,
  FollowRequest,
  LookupRequest,
  PostRequest,
  Problem,
  ReadRequest,
  RenameRequest,
  Settings,
} from "@/api/types.gen";
import { IMAGE_TYPES, MaxUploadBytes } from "@/lib/attach";
import { accountHandlers, isOpen, signedIn } from "./account";
import { adminHandlers } from "./admin";
import { db } from "./db";
import { feedHandlers } from "./feed";

/**
 * The mock API: the same routes and shapes as the Go server (internal/api),
 * over the in-memory pod in db.ts. ?scenario=slow adds latency.
 */

const slow = () => new URLSearchParams(location.search).get("scenario") === "slow";
const wait = () => delay(slow() ? 900 : 60 + Math.random() * 120);

const problem = (status: number, code: string, title: string, detail?: string) =>
  HttpResponse.json<Problem>(
    { type: "about:blank", title, status, code, detail },
    {
      status,
      headers: { "Content-Type": "application/problem+json" },
    },
  );
const notFound = () => problem(404, "not_found", "Not found");

const before = (req: Request) => new URL(req.url).searchParams.get("before") ?? undefined;

// Signed out, what a pod open to readers shows them (internal/server/
// open.go), as theirs: nothing unread, bookmarked, their own or held.
const asReader = (v: unknown): unknown => {
  if (Array.isArray(v)) return v.map(asReader);
  if (!v || typeof v !== "object") return v;
  const o: Record<string, unknown> = {};
  for (const [k, x] of Object.entries(v)) o[k] = asReader(x);
  if ("hash" in o && "feed" in o && o.state && typeof o.state === "object") {
    o.state = { ...(o.state as object), read: true, own: false, bookmarked: false, held: undefined };
  }
  if ("rootHash" in o && "unread" in o) o.unread = 0;
  return o;
};

/** A readable route's answer: signed in, as is; signed out, a reader's, if the pod is open to them. */
function readable(data: unknown, status = 200) {
  if (signedIn()) return HttpResponse.json(data as object, { status });
  if (!isOpen()) return problem(401, "signed_out", "Signed out");
  return HttpResponse.json(asReader(data) as object, { status });
}

export const handlers = [
  ...accountHandlers,
  ...adminHandlers,
  ...feedHandlers,
  http.put("/api/me/settings", async ({ request }) =>
    HttpResponse.json<Settings>(db.updateSettings((await request.json()) as Partial<Settings>)),
  ),
  http.get("/api/counts", () => HttpResponse.json(db.counts())),

  http.get("/api/timeline", async ({ request }) => {
    await wait();
    const view = new URL(request.url).searchParams.get("view");
    return HttpResponse.json(view === "grouped" ? db.conversations(before(request)) : db.list("timeline", before(request)));
  }),
  http.get("/api/conversations", async ({ request }) => {
    await wait();
    return HttpResponse.json(db.conversations(before(request)));
  }),
  http.get("/api/unread", async ({ request }) => {
    await wait();
    return HttpResponse.json(db.list("unread", before(request)));
  }),
  http.get("/api/mentions", async ({ request }) => {
    await wait();
    return HttpResponse.json(db.list("mentions", before(request)));
  }),
  http.get("/api/pod", async ({ request }) => {
    await wait();
    const view = new URL(request.url).searchParams.get("view");
    const reader = !signedIn();
    return readable(
      view === "grouped" ? db.conversations(before(request), undefined, "pod", reader) : db.list("pod", before(request), undefined, reader),
    );
  }),
  http.get("/api/bookmarks", async ({ request }) => {
    await wait();
    return HttpResponse.json(db.list("bookmarks", before(request)));
  }),
  http.get("/api/search", async ({ request }) => {
    await wait();
    const p = new URL(request.url).searchParams;
    return HttpResponse.json(db.search(p.get("q") ?? "", before(request), p.get("order") === "dmy"));
  }),
  http.post("/api/read", async ({ request }) => {
    return HttpResponse.json({ marked: db.markRead((await request.json()) as ReadRequest) });
  }),

  http.get("/api/twts/:hash", async ({ params }) => {
    await wait();
    const t = db.twt(String(params.hash));
    return t ? readable(t) : notFound();
  }),
  http.get("/api/twts/:hash/reply", ({ params, request }) => {
    const branch = new URL(request.url).searchParams.get("branch") === "1";
    const p = db.replyPrefill(String(params.hash), branch);
    return p ? HttpResponse.json(p) : notFound();
  }),
  http.get("/api/threads/:hash", async ({ params }) => {
    await wait();
    const th = db.thread(String(params.hash));
    // Signed out, as the pod: a hash it hasn't seen, with no replies, isn't there.
    return !signedIn() && isOpen() && th.size === 0 ? problem(404, "not_found", "No such conversation") : readable(th);
  }),
  http.post("/api/twts", async ({ request }) => {
    await wait();
    const req = (await request.json()) as PostRequest;
    if (!req.text.trim() && !req.images?.length) return problem(422, "empty_twt", "Write something first");
    const images = db.imageLines(req);
    if (typeof images === "string") return problem(422, "bad_images", images);
    return HttpResponse.json(db.post(req), { status: 201 });
  }),
  http.post("/api/uploads", async ({ request }) => {
    const file = (await request.formData()).get("file");
    if (!(file instanceof File)) return problem(400, "no_file", "Choose an image to upload");
    if (!IMAGE_TYPES.includes(file.type)) return problem(415, "unsupported_type", "Only JPEG, PNG, GIF and WebP images can be uploaded");
    if (file.size > MaxUploadBytes) return problem(413, "too_large", "Images can be up to 10 MB");
    // Roughly what a home connection and a re-encode take; ?scenario=slow for a phone.
    await delay(slow() ? 2500 : 300 + Math.min(file.size / 4000, 1200));
    return HttpResponse.json(await db.upload(file), { status: 201 });
  }),
  http.get("/media/:name", ({ params }) => {
    const u = db.media(String(params.name));
    if (!u) return notFound();
    return new HttpResponse(u.blob, { headers: { "Content-Type": u.blob.type, "Cache-Control": "public, max-age=31536000, immutable" } });
  }),
  http.patch("/api/twts/:hash", async ({ params, request }) => {
    const { text, picked } = (await request.json()) as EditRequest; // whole, as this page sends
    const t = db.edit(String(params.hash), text, picked);
    return t ? HttpResponse.json(t) : notFound();
  }),
  http.delete("/api/twts/:hash", ({ params }) => (db.remove(String(params.hash)) ? new HttpResponse(null, { status: 204 }) : notFound())),
  http.post("/api/holds/release", () => HttpResponse.json({ released: db.release() })),
  http.put("/api/twts/:hash/read", ({ params }) => {
    db.setRead([String(params.hash)], true);
    return new HttpResponse(null, { status: 204 });
  }),
  http.delete("/api/twts/:hash/read", ({ params }) => {
    db.setRead([String(params.hash)], false);
    return new HttpResponse(null, { status: 204 });
  }),
  http.put("/api/twts/:hash/bookmark", ({ params }) => {
    db.setBookmark(String(params.hash), true);
    return new HttpResponse(null, { status: 204 });
  }),
  http.delete("/api/twts/:hash/bookmark", ({ params }) => {
    db.setBookmark(String(params.hash), false);
    return new HttpResponse(null, { status: 204 });
  }),

  http.get("/api/feeds/:id", async ({ params }) => {
    await wait();
    const f = db.feed(Number(params.id));
    return f ? readable(f) : notFound();
  }),
  http.get("/api/feeds/:id/twts", async ({ params, request }) => {
    await wait();
    const archive = new URL(request.url).searchParams.get("archive") === "1";
    return readable(db.feedTwts(Number(params.id), before(request), archive));
  }),
  http.get("/api/feeds/:id/card", ({ params }) => {
    const c = db.card(Number(params.id));
    return c ? readable(c) : notFound();
  }),
  http.get("/api/following", async () => {
    await wait();
    return HttpResponse.json(db.following());
  }),
  http.get("/api/followers", async () => {
    await wait();
    return HttpResponse.json(db.followers());
  }),
  http.post("/api/followers/seen", async () => {
    await wait();
    db.followersSeen();
    return new HttpResponse(null, { status: 204 });
  }),
  http.get("/api/discover", async () => {
    await wait();
    return HttpResponse.json(db.discover());
  }),
  http.post("/api/follows", async ({ request }) => {
    await wait();
    const req = (await request.json()) as FollowRequest;
    if (!/^(https?|gemini|gopher):\/\/\S+$/.test(req.url)) {
      return problem(422, "bad_url", "That doesn't look like a feed URL");
    }
    return HttpResponse.json(db.follow(req), { status: 201 });
  }),
  http.patch("/api/follows/:id", async ({ params, request }) => {
    await wait();
    const { nick } = (await request.json()) as RenameRequest;
    if (/[<>]/.test(nick)) return problem(422, "bad_nick", "That name doesn't work", "A name can't have < or > in it.");
    const f = db.rename(Number(params.id), nick);
    return f ? HttpResponse.json(f) : notFound();
  }),
  http.delete("/api/follows/:id", ({ params }) => {
    db.unfollow(Number(params.id));
    return new HttpResponse(null, { status: 204 });
  }),
  http.put("/api/mutes/:id", ({ params }) => {
    db.mute(Number(params.id), true);
    return new HttpResponse(null, { status: 204 });
  }),
  http.delete("/api/mutes/:id", ({ params }) => {
    db.mute(Number(params.id), false);
    return new HttpResponse(null, { status: 204 });
  }),
  http.get("/api/me/filters", () => HttpResponse.json({ items: db.filters })),
  http.post("/api/me/filters", async ({ request }) => {
    const f = db.addFilter((await request.json()) as FilterRequest);
    if (typeof f === "string") {
      const exists = f.startsWith("You already");
      return HttpResponse.json<Problem>(
        {
          type: "about:blank",
          title: exists ? "You have that filter" : "That filter doesn't work",
          status: exists ? 409 : 422,
          code: exists ? "filter_exists" : "bad_filter",
          fields: { value: f },
        },
        { status: exists ? 409 : 422, headers: { "Content-Type": "application/problem+json" } },
      );
    }
    return HttpResponse.json(f, { status: 201 });
  }),
  http.delete("/api/me/filters/:id", ({ params }) =>
    db.deleteFilter(Number(params.id)) ? new HttpResponse(null, { status: 204 }) : notFound(),
  ),
  http.get("/api/mutes", () => HttpResponse.json(db.mutesList())),
  http.put("/api/threads/:hash/mute", ({ params }) => {
    db.muteThread(String(params.hash), true);
    return new HttpResponse(null, { status: 204 });
  }),
  http.delete("/api/threads/:hash/mute", ({ params }) => {
    db.muteThread(String(params.hash), false);
    return new HttpResponse(null, { status: 204 });
  }),
  http.post("/api/feeds/lookup", async ({ request }) => {
    await delay(slow() ? 1500 : 400); // the pod peeks at it first
    const { url } = (await request.json()) as LookupRequest;
    if (!/^(https?|gemini|gopher):\/\/\S+$/.test(url.trim())) return problem(422, "bad_url", "That doesn't look like a feed URL");
    return HttpResponse.json(db.lookup(url.trim()));
  }),
  http.post("/api/admin/certs/:server/:decision", async ({ params, request }) => {
    const trust = params.decision === "trust";
    if (trust) (await request.json()) as CertDecision;
    return db.decideCert(decodeURIComponent(String(params.server)), trust)
      ? new HttpResponse(null, { status: 204 })
      : problem(404, "not_found", "No certificate is waiting for review there");
  }),
  // Passkeys: listed and removed; the prototype can't make or check one.
  http.get("/api/passkeys", () => HttpResponse.json(db.passkeys)),
  http.delete("/api/passkeys/:id", ({ params }) => {
    db.passkeys = db.passkeys.filter((k) => k.id !== Number(params.id));
    return new HttpResponse(null, { status: 204 });
  }),
  http.post("/api/passkeys/register", () => problem(501, "passkeys_unavailable", "The prototype can't make passkeys")),
  http.post("/api/passkeys/login", () => problem(501, "passkeys_unavailable", "The prototype can't check passkeys")),

  // Connected apps: any code has an app waiting, but GONE-GONE.
  http.get("/api/apps", () => HttpResponse.json(db.apps)),
  http.delete("/api/apps/:id", ({ params }) => {
    db.apps = db.apps.filter((a) => a.id !== Number(params.id));
    return new HttpResponse(null, { status: 204 });
  }),
  http.get("/api/connect/:code", ({ params }) =>
    String(params.code).toUpperCase() === "GONE-GONE"
      ? problem(
          404,
          "connect_unknown",
          "No app is waiting with that code",
          "Check the code, or start again in the app: codes last ten minutes and work once.",
        )
      : HttpResponse.json({
          code: String(params.code).toUpperCase(),
          name: "twtxter on laptop",
          ip: "203.0.113.7",
          expiresAt: Date.now() + 9 * 60_000,
        } satisfies ConnectPending),
  ),
  http.post("/api/connect/:code", async ({ request }) => {
    const { approve } = (await request.json()) as ConnectDecision;
    if (approve) db.apps = [...db.apps, { id: Date.now(), name: "twtxter on laptop", createdAt: Date.now(), ip: "203.0.113.7" }];
    return new HttpResponse(null, { status: 204 });
  }),

  // Push: the prototype can't, but answers as the pod would.
  http.get("/api/push/key", () =>
    HttpResponse.json({ key: "BMockMockMockMockMockMockMockMockMockMockMockMockMockMockMockMockMockMockMockMockMockMockMo" }),
  ),
  http.post("/api/push/subscriptions", () => new HttpResponse(null, { status: 204 })),
  http.delete("/api/push/subscriptions", () => new HttpResponse(null, { status: 204 })),
  http.post("/api/push/test", () => problem(409, "no_subscriptions", "Notifications aren't on in any browser")),
  http.post("/api/presence", () => new HttpResponse(null, { status: 204 })),

  // Public pages: the people on the pod and their twts, signed out too.
  http.get("/api/public/users/:nick", ({ params }) => {
    const f = db.localFeed(String(params.nick));
    return f ? HttpResponse.json(db.feed(f.id)) : problem(404, "not_found", "Nobody here goes by that name");
  }),
  http.get("/api/public/users/:nick/twts", ({ params, request }) => {
    const f = db.localFeed(String(params.nick));
    if (!f) return problem(404, "not_found", "Nobody here goes by that name");
    const page = db.feedTwts(f.id, before(request), false);
    return HttpResponse.json({ ...page, items: page.items.filter((t) => !t.state.held) });
  }),
  http.get("/api/public/twts/:hash", ({ params }) => {
    const t = db.twt(String(params.hash));
    return t?.feed.local && !t.state.held ? HttpResponse.json(t) : problem(404, "not_found", "No such twt here");
  }),
  http.get("/api/nicks", ({ request }) => HttpResponse.json(db.nicks(new URL(request.url).searchParams.get("q") ?? ""))),

  sse("/api/events", ({ client, request }) => {
    startArrivals();
    let off = () => {};
    const stop = () => off();
    off = db.subscribe((e) => {
      try {
        client.send({ event: e.event, data: e.data } as never);
      } catch {
        stop();
      }
    });
    request.signal.addEventListener("abort", stop);
    client.send({ event: "counts", data: db.counts() } as never);
  }),
];

// For scripted checks (scripts/keys.mjs): bring a twt in on demand.
Object.assign(globalThis, { __twtxterMock: { arrive: () => db.arrive()?.hash } });

// Twts trickle in while the prototype is open: one timer for all
// connections.
let arriving = false;
function startArrivals() {
  if (arriving) return;
  arriving = true;
  const params = new URLSearchParams(location.search);
  if (params.get("scenario") === "quiet") return;
  setTimeout(() => db.arrive(), 12_000);
  setInterval(() => db.arrive(), slow() ? 20_000 : 38_000);
}
