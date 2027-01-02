import { delay, HttpResponse, http } from "msw";
import type { Domain, DomainRequest, ImportProgress, ImportRequest, Problem, Profile } from "@/api/types.gen";
import { IMAGE_TYPES } from "@/lib/attach";
import { db } from "./db";

/*
 * The viewer's feed in the mock: its profile, custom domains and import.
 * A domain verifies on the second try, the first finding no record yet.
 * Import only works into an empty feed, and the snapshot's user has
 * posted, so ?scenario=newfeed pretends they haven't. The same goes for
 * making a domain the main address (only the flags change here).
 */

const problem = (status: number, code: string, title: string, fields?: Record<string, string>) =>
  HttpResponse.json<Problem>(
    { type: "about:blank", title, status, code, fields },
    { status, headers: { "Content-Type": "application/problem+json" } },
  );

const newFeed = new URLSearchParams(location.search).get("scenario") === "newfeed";
let imported = false;
let stampClient = true;

const profile = (): Profile => ({
  url: db.me.url,
  description: db.me.description ?? "",
  links: db.me.links ?? [],
  followsPublic: true,
  stampClient,
  canImport: newFeed && !imported,
  avatar: db.me.avatar || undefined,
});

let followsPublic = true;
const domains = new Map<string, Domain & { tries: number }>();

let mainHost = "";

/** The pod's domains, which the admin mock adds and removes; users counts others than the viewer. */
export const podDomains = new Map<string, { createdAt: number; users: number }>([
  ["twtxt.example", { createdAt: Date.now() - 30 * 86400_000, users: 3 }],
]);
const using = new Set<string>();

const out = ({ tries: _, ...d }: Domain & { tries: number }): Domain =>
  d.verifiedAt ? { ...d, main: d.host === mainHost, switchable: profile().canImport } : d;

const podOut = (host: string): Domain => {
  const nick = db.snap.user.nick;
  const d: Domain = {
    host,
    feedUrl: `https://${host}/~${nick}/twtxt.txt`,
    recordName: "",
    recordValue: "",
    pod: true,
    inUse: using.has(host),
  };
  return d.inUse ? { ...d, main: host === mainHost, switchable: profile().canImport } : d;
};

const listDomains = () => ({ items: [...[...domains.values()].map(out), ...[...podDomains.keys()].sort().map(podOut)] });

/** The admin mock removed a pod domain. */
export const droppedPodDomain = (host: string) => {
  using.delete(host);
  if (mainHost === host) mainHost = "";
};
export const usesPodDomain = (host: string) => using.has(host);

export const feedHandlers = [
  http.get("/api/me/profile", () => HttpResponse.json({ ...profile(), followsPublic })),

  http.put("/api/me/profile", async ({ request }) => {
    const p = (await request.json()) as Profile;
    await delay(200);
    const bad = p.links.find((l) => l.url && !/^(https?|gemini|gopher):\/\//.test(l.url));
    if (bad) return problem(422, "bad_link", "A link needs a full address", { links: `${bad.url} isn't a full address.` });
    db.me.description = p.description.trim() || undefined;
    // Every https page links back here.
    db.me.links = p.links
      .filter((l) => l.url.trim())
      .map(({ title, url }) => ({ title, url, verified: url.startsWith("https://") || undefined }));
    followsPublic = p.followsPublic;
    stampClient = p.stampClient ?? stampClient;
    return HttpResponse.json({ ...profile(), followsPublic });
  }),

  http.put("/api/me/avatar", async ({ request }) => {
    const file = (await request.formData()).get("file");
    if (!(file instanceof File)) return problem(400, "no_file", "Choose an image to upload");
    if (!IMAGE_TYPES.includes(file.type)) return problem(415, "unsupported_type", "Only JPEG, PNG, GIF and WebP images can be uploaded.");
    await delay(500);
    db.setAvatar(file);
    return HttpResponse.json({ ...profile(), followsPublic });
  }),
  http.delete("/api/me/avatar", () => {
    db.setAvatar(null);
    return HttpResponse.json({ ...profile(), followsPublic });
  }),

  http.get("/api/me/domains", () => HttpResponse.json(listDomains())),

  http.post("/api/me/domains", async ({ request }) => {
    const req = (await request.json()) as DomainRequest;
    await delay(200);
    const host = req.host.trim().toLowerCase().replace(/\.$/, "");
    if (!/^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$/.test(host) || /^[\d.]+$/.test(host))
      return problem(422, "bad_host", "That isn't a domain name", { host: "Enter a domain such as feed.example.com." });
    const path = req.path?.trim() || "/twtxt.txt";
    if (!/^(\/[A-Za-z0-9._~-]+)*\/[A-Za-z0-9_~-][A-Za-z0-9._~-]*\.txt$/.test(path) || path.includes(".."))
      return problem(422, "bad_path", "That isn't a feed path", { path: "A path such as /twtxt.txt, ending in .txt." });
    if (domains.has(host))
      return problem(409, "domain_taken", "That domain is already on this pod", { host: "Someone here already added it." });
    const token = Math.random().toString(36).slice(2, 14);
    const d = { host, feedUrl: `https://${host}${path}`, recordName: `_twtxter.${host}`, recordValue: `twtxter-verify=${token}`, tries: 0 };
    domains.set(host, d);
    return HttpResponse.json(out(d), { status: 201 });
  }),

  http.post("/api/me/domains/:host/verify", async ({ params }) => {
    const d = domains.get(String(params.host));
    if (!d) return problem(404, "not_found", "No such domain");
    await delay(600);
    d.tries++;
    if (!d.verifiedAt && d.tries < 2) {
      return HttpResponse.json<Domain>({
        ...out(d),
        error: `No TXT record ${d.recordName} with the value ${d.recordValue} yet. DNS changes can take a while to show.`,
      });
    }
    d.verifiedAt ||= Date.now();
    return HttpResponse.json(out(d));
  }),

  http.delete("/api/me/domains/:host", ({ params }) => {
    const host = String(params.host);
    if (podDomains.has(host)) using.delete(host);
    else if (!domains.delete(host)) return problem(404, "not_found", "No such domain");
    if (mainHost === host) mainHost = "";
    return new HttpResponse(null, { status: 204 });
  }),

  http.post("/api/me/domains/:host/use", async ({ params }) => {
    const host = String(params.host);
    if (!podDomains.has(host)) return problem(404, "not_found", "No such pod domain");
    await delay(300);
    using.add(host);
    return HttpResponse.json(listDomains());
  }),

  http.all("/api/me/domains/:host/main", async ({ params, request }) => {
    const host = String(params.host);
    const d = domains.get(host);
    if (!d && !podDomains.has(host)) return problem(404, "not_found", "No such domain");
    if (d && !d.verifiedAt) return problem(409, "not_verified", "Verify the domain first");
    if (!d && !using.has(host)) return problem(409, "not_in_use", "Use the domain first");
    const on = request.method === "POST";
    if (on !== (mainHost === host) && !profile().canImport) return problem(409, "feed_not_empty", "Your feed already has twts");
    await delay(300);
    if (on) mainHost = host;
    else if (mainHost === host) mainHost = "";
    return HttpResponse.json(listDomains());
  }),

  http.post("/api/me/import", async ({ request }) => {
    const { url } = (await request.json()) as ImportRequest;
    if (!/^(https?|gemini|gopher):\/\/\S+$/.test(url.trim()))
      return problem(422, "bad_url", "That doesn't look like a feed URL", { url: "Enter the feed's full URL." });
    if (!profile().canImport) return problem(409, "feed_not_empty", "Your feed here already has twts");
    const steps: ImportProgress[] = [
      { stage: "fetching", twts: 0, archives: 0, follows: 0 },
      { stage: "archives", twts: 214, archives: 0, follows: 0 },
      { stage: "archives", twts: 1214, archives: 1, follows: 0 },
      { stage: "following", twts: 1214, archives: 1, follows: 0 },
      { stage: "writing", twts: 1214, archives: 1, follows: 9 },
      { stage: "done", twts: 1214, archives: 1, follows: 9 },
    ];
    steps.forEach((s, i) => {
      setTimeout(() => db.emit("import", s), 400 * (i + 1));
    });
    setTimeout(() => {
      imported = true;
    }, 400 * steps.length);
    return HttpResponse.json(steps[0], { status: 202 });
  }),
];
