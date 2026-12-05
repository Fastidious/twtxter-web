import { delay, HttpResponse, http } from "msw";
import type { Domain, DomainRequest, ImportProgress, ImportRequest, Problem, Profile } from "@/api/types.gen";
import { IMAGE_TYPES } from "@/lib/attach";
import { db } from "./db";

/*
 * The viewer's feed in the mock: its profile, custom domains and import.
 * A domain verifies on the second try, the first finding no record yet.
 * Import only works into an empty feed, and the snapshot's user has
 * posted, so ?scenario=newfeed pretends they haven't.
 */

const problem = (status: number, code: string, title: string, fields?: Record<string, string>) =>
  HttpResponse.json<Problem>(
    { type: "about:blank", title, status, code, fields },
    { status, headers: { "Content-Type": "application/problem+json" } },
  );

const newFeed = new URLSearchParams(location.search).get("scenario") === "newfeed";
let imported = false;

const profile = (): Profile => ({
  url: db.me.url,
  description: db.me.description ?? "",
  links: db.me.links ?? [],
  followsPublic: true,
  canImport: newFeed && !imported,
  avatar: db.me.avatar || undefined,
});

let followsPublic = true;
const domains = new Map<string, Domain & { tries: number }>();

const out = ({ tries: _, ...d }: Domain & { tries: number }): Domain => d;

export const feedHandlers = [
  http.get("/api/me/profile", () => HttpResponse.json({ ...profile(), followsPublic })),

  http.put("/api/me/profile", async ({ request }) => {
    const p = (await request.json()) as Profile;
    await delay(200);
    const bad = p.links.find((l) => l.url && !/^(https?|gemini|gopher):\/\//.test(l.url));
    if (bad) return problem(422, "bad_link", "A link needs a full address", { links: `${bad.url} isn't a full address.` });
    db.me.description = p.description.trim() || undefined;
    db.me.links = p.links.filter((l) => l.url.trim());
    followsPublic = p.followsPublic;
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

  http.get("/api/me/domains", () => HttpResponse.json({ items: [...domains.values()].map(out) })),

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

  http.delete("/api/me/domains/:host", ({ params }) =>
    domains.delete(String(params.host)) ? new HttpResponse(null, { status: 204 }) : problem(404, "not_found", "No such domain"),
  ),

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
