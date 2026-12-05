// Passkeys in Chrome, with its virtual authenticator: added in settings,
// then signing in with one, from the nick field's autofill and from the
// button, then removed. Browsers refuse passkeys for an IP address, so
// run a devpod on localhost:
//   go run ./tools/devpod -listen localhost:8090 -fixtures 127.0.0.1:8091
//   node scripts/passkeys.mjs [http://localhost:8090]
import { launch, sleep } from "./cdp.mjs";
const app = process.argv[2] ?? "http://localhost:8090";
const b = await launch(app, "./shots/passkey", 9346);
const until = async (expr, ms = 8000) => { for (const end = Date.now() + ms; Date.now() < end; await sleep(200)) if (await b.evaluate(expr)) return true; return false; };
const toast = () => b.evaluate(`[...document.querySelectorAll("[data-sonner-toast]")].map((t) => t.innerText.replace(/\\s+/g, " ")).join(" | ")`);
await b.size(1440, 1000);
await b.send("WebAuthn.enable");
const { authenticatorId } = await b.send("WebAuthn.addVirtualAuthenticator", {
  options: { protocol: "ctap2", transport: "internal", hasResidentKey: true, hasUserVerification: true, isUserVerified: true, automaticPresenceSimulation: true },
});
await b.send("Page.navigate", { url: app + "/login" });
await until(`!!document.querySelector('input[autocomplete~="username"]')`);
console.log("nick field autocomplete:", await b.evaluate(`document.querySelector('input[autocomplete~="username"]').getAttribute("autocomplete")`));
console.log("passkey button:", await b.evaluate(`[...document.querySelectorAll("button")].some((x) => x.textContent.includes("Sign in with a passkey"))`));
await b.evaluate(`(() => { for (const [s,v] of [['input[autocomplete~="username"]','ada'],['input[type="password"]','ada password']]) { const el=document.querySelector(s); el.focus(); Object.getOwnPropertyDescriptor(HTMLInputElement.prototype,"value").set.call(el,v); el.dispatchEvent(new Event("input",{bubbles:true})); } document.querySelector('form button[type="submit"]').click(); })()`);
console.log("signed in with password:", await until(`location.pathname === "/" && !!document.querySelector("main article")`, 10000));

await b.send("Page.navigate", { url: app + "/settings" });
await until(`[...document.querySelectorAll("main button")].some((x) => x.textContent.trim() === "Add a passkey" && !x.disabled)`, 10000);
const count = () => b.evaluate(`document.querySelectorAll('ul[aria-label="Your passkeys"] li').length`);
await sleep(500);
const before = await count();
await b.evaluate(`[...document.querySelectorAll("main button")].find((x) => x.textContent.trim() === "Add a passkey").click()`);
const added = await until(`document.querySelectorAll('ul[aria-label="Your passkeys"] li').length === ${before + 1}`, 10000);
console.log("added:", added, "|", await toast(), "|", await b.evaluate(`document.querySelector('ul[aria-label="Your passkeys"]')?.innerText.replace(/\\s+/g, " ")`));
const creds = await b.send("WebAuthn.getCredentials", { authenticatorId });
console.log("on the authenticator:", creds.credentials.length, "resident:", creds.credentials[0]?.isResidentCredential, "rp:", creds.credentials[0]?.rpId);
await b.shot("settings-passkey");

// Signed out, the nick field's autofill offers the passkey; the virtual
// authenticator picks it at once.
console.log("logout:", await b.evaluate(`fetch("/api/logout", { method: "POST" }).then((r) => r.status)`));
await b.send("Page.navigate", { url: app + "/login" });
const byAutofill = await until(`location.pathname === "/" && !!document.querySelector("main article")`, 10000);
console.log("signed in from the autofill:", byAutofill, "as", await b.evaluate(`fetch("/api/session").then((r) => r.json()).then((s) => s.user?.nick ?? "nobody")`));

// And with the button, where the browser has no autofill for passkeys.
await b.evaluate(`fetch("/api/logout", { method: "POST" }).then((r) => r.status)`);
await b.send("Page.addScriptToEvaluateOnNewDocument", { source: "PublicKeyCredential.isConditionalMediationAvailable = async () => false;" });
await b.send("Page.navigate", { url: app + "/login" });
await until(`[...document.querySelectorAll("button")].some((x) => x.textContent.includes("Sign in with a passkey"))`);
await sleep(800);
const still = await b.evaluate("location.pathname");
await b.evaluate(`[...document.querySelectorAll("button")].find((x) => x.textContent.includes("Sign in with a passkey")).click()`);
const inByKey = still === "/login" && (await until(`location.pathname === "/" && !!document.querySelector("main article")`, 10000));
const who = await b.evaluate(`fetch("/api/session").then((r) => r.json()).then((s) => s.user?.nick ?? "nobody")`);
console.log("waited at", still, "| signed in with the button:", inByKey, "as", who);

// Removed.
await b.send("Page.navigate", { url: app + "/settings" });
await until(`!!document.querySelector('ul[aria-label="Your passkeys"] li button')`, 10000);
await sleep(500);
const had = await count();
await b.evaluate(`[...document.querySelectorAll('ul[aria-label="Your passkeys"] li')].at(-1).querySelector("button").click()`);
const removed = await until(`document.querySelectorAll('ul[aria-label="Your passkeys"] li').length === ${had - 1}`, 8000);
console.log("removed:", removed);
console.log("errors:", b.errors.slice(0, 3), "csp:", b.violations);
const ok = added && byAutofill && inByKey && removed && who === "ada" && b.errors.length === 0 && b.violations.length === 0;
console.log(ok ? "ok" : "FAIL");
b.close();
process.exit(ok ? 0 : 1);
