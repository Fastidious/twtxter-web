import { delay, HttpResponse, http } from "msw";
import {
  type Invite,
  InviteDays,
  type InviteInfo,
  type Invites,
  type JoinRequest,
  type LoginRequest,
  type PasswordRequest,
  type Problem,
  type Session,
  type SetupRequest,
} from "@/api/types.gen";
import { db } from "./db";

/*
 * Accounts in the mock: whoever signs in is the snapshot's user, whatever
 * nick they choose. Signed in by default; ?scenario=signedout starts signed
 * out, ?scenario=reader signed out on a pod open to readers, and
 * ?scenario=setup as a pod with no accounts yet. The tab remembers the
 * state, and the admin page's switch for readers, across reloads. Invite
 * links /join/used, /join/expired and /join/revoked show those failures;
 * any other code works.
 */

type State = "in" | "out" | "setup";
const KEY = "mock.account";
const OPEN = "mock.openReading";
const scenario = new URLSearchParams(location.search).get("scenario");
let state: State =
  scenario === "signedout" || scenario === "reader"
    ? "out"
    : scenario === "setup"
      ? "setup"
      : ((sessionStorage.getItem(KEY) as State | null) ?? "in");
let openReading = scenario === "reader" || (scenario !== "signedout" && sessionStorage.getItem(OPEN) === "1");
const DESCRIPTION = "mock.podDescription";
let description = sessionStorage.getItem(DESCRIPTION) ?? "";
const WORDMARK = "mock.wordmark";
let wordmark = sessionStorage.getItem(WORDMARK) ?? "";

function become(s: State) {
  state = s;
  try {
    sessionStorage.setItem(KEY, s);
  } catch {}
}

/** Signed in: the mock's one account. */
export const signedIn = () => state === "in";
/** Whether anyone may read the pod signed out (internal/server/open.go). */
export const isOpen = () => openReading;
export function setOpen(on: boolean) {
  openReading = on;
  try {
    sessionStorage.setItem(OPEN, on ? "1" : "0");
  } catch {}
}

/** The pod's description, which an admin writes (internal/server/description.go). */
export function setDescription(d: string) {
  description = d;
  try {
    sessionStorage.setItem(DESCRIPTION, d);
  } catch {}
}

/** The word at the top, which an admin writes (internal/server/wordmark.go). */
export function setWordmark(w: string) {
  wordmark = w;
  try {
    sessionStorage.setItem(WORDMARK, w);
  } catch {}
}

// The prototype shows passkeys, but can't make or check them.
export const pod = () => ({ ...db.snap.pod, passkeys: true, openReading, description, wordmark });

const session = (): Session =>
  state === "in"
    ? { pod: pod(), user: { ...db.snap.user, inviteQuota: -1 }, settings: db.settings, setupNeeded: false }
    : { pod: pod(), setupNeeded: state === "setup" };

const problem = (status: number, code: string, title: string, detail?: string, fields?: Record<string, string>) =>
  HttpResponse.json<Problem>(
    { type: "about:blank", title, status, code, detail, fields },
    { status, headers: { "Content-Type": "application/problem+json" } },
  );

// The pod's rules for a new account (internal/auth).
function invalid(nick: string, password: string): Record<string, string> | undefined {
  const fields: Record<string, string> = {};
  if (!/^[a-z][a-z0-9_-]{1,31}$/.test(nick.trim().toLowerCase()))
    fields.nick = "Use 2 to 32 lowercase letters, digits, - or _, starting with a letter.";
  const n = [...password].length;
  if (n < 10) fields.password = "Use at least 10 characters.";
  else if (n > 256) fields.password = "Use at most 256 characters.";
  return Object.keys(fields).length ? fields : undefined;
}

const DAY = 86_400_000;
const start = Date.now();
let invites: Invite[] = [
  { id: 3, status: "open", createdAt: start - DAY, expiresAt: start + 6 * DAY },
  { id: 2, status: "used", createdAt: start - 12 * DAY, expiresAt: start - 5 * DAY, usedBy: "lin", usedAt: start - 11 * DAY },
  { id: 1, status: "revoked", createdAt: start - 30 * DAY, expiresAt: start - 23 * DAY },
];

/** The signed-in admin's invites, for the admin page's list of everyone's. */
export const myInvites = () => invites;
export function withdrawMine(id: number): boolean {
  if (!invites.some((i) => i.id === id && i.status === "open")) return false;
  invites = invites.map((i) => (i.id === id ? { ...i, status: "revoked" } : i));
  return true;
}

const gone: Record<string, [string, string, string]> = {
  used: ["invite_used", "Invite used", "This invite has been used. Ask whoever sent it for a new one."],
  revoked: ["invite_revoked", "Invite withdrawn", "This invite was withdrawn. Ask whoever sent it for a new one."],
  expired: ["invite_expired", "Invite expired", "This invite has expired. Ask whoever sent it for a new one."],
};

export const accountHandlers = [
  http.get("/api/session", () => HttpResponse.json(session())),

  http.post("/api/login", async ({ request }) => {
    const { nick, password } = (await request.json()) as LoginRequest;
    await delay(350);
    if (nick.trim().toLowerCase() !== db.snap.user.nick || !password) {
      return problem(401, "bad_credentials", "Not signed in", "That nick and password don't match.");
    }
    become("in");
    return HttpResponse.json(session());
  }),

  http.post("/api/logout", () => {
    become("out");
    return new HttpResponse(null, { status: 204 });
  }),

  http.post("/api/setup", async ({ request }) => {
    const r = (await request.json()) as SetupRequest;
    await delay(350);
    if (state !== "setup") return problem(409, "setup_done", "Already set up", "This pod already has an admin. Sign in instead.");
    const fields = invalid(r.nick, r.password);
    if (fields) return problem(422, "invalid", "Check the form", undefined, fields);
    become("in");
    return HttpResponse.json(session());
  }),

  http.get("/api/invites/:code", async ({ params }) => {
    await delay(200);
    const g = gone[String(params.code)];
    if (g) return problem(410, ...g);
    const info: InviteInfo = { inviter: "prologic", expiresAt: Date.now() + 5 * DAY, pod: db.snap.pod };
    return HttpResponse.json(info);
  }),

  http.post("/api/join", async ({ request }) => {
    const r = (await request.json()) as JoinRequest;
    await delay(350);
    const g = gone[r.code];
    if (g) return problem(410, ...g);
    const fields = invalid(r.nick, r.password);
    if (fields) return problem(422, "invalid", "Check the form", undefined, fields);
    if (r.nick.trim().toLowerCase() === db.snap.user.nick) {
      return problem(409, "nick_taken", "Nick taken", undefined, { nick: "Someone here already has this nick." });
    }
    become("in");
    return HttpResponse.json(session());
  }),

  http.get("/api/me/invites", () => HttpResponse.json<Invites>({ items: invites, left: -1 })),

  http.post("/api/me/invites", async () => {
    await delay(250);
    const now = Date.now();
    const inv: Invite = {
      id: Math.max(0, ...invites.map((i) => i.id)) + 1,
      status: "open",
      createdAt: now,
      expiresAt: now + InviteDays * DAY,
    };
    invites = [inv, ...invites];
    const code = Array.from(crypto.getRandomValues(new Uint8Array(12)), (b) => "abcdefghijkmnpqrstuvwxyz23456789"[b % 32]).join("");
    return HttpResponse.json<Invite>({ ...inv, url: `${location.origin}/join/${code}` }, { status: 201 });
  }),

  http.delete("/api/me/invites/:id", ({ params }) => {
    const id = Number(params.id);
    const inv = invites.find((i) => i.id === id && i.status === "open");
    if (!inv) return problem(404, "not_found", "No such invite", "That invite is used, expired or already withdrawn.");
    invites = invites.map((i) => (i.id === id ? { ...i, status: "revoked" } : i));
    return new HttpResponse(null, { status: 204 });
  }),

  // The mock doesn't know a password: "wrong" is the wrong one.
  http.put("/api/me/password", async ({ request }) => {
    const r = (await request.json()) as PasswordRequest;
    await delay(350);
    if (r.current === "wrong")
      return problem(403, "bad_credentials", "Wrong password", undefined, { current: "That isn't your current password." });
    if ([...r.new].length < 10) return problem(422, "invalid", "Check the form", undefined, { new: "Use at least 10 characters." });
    return new HttpResponse(null, { status: 204 });
  }),
];
