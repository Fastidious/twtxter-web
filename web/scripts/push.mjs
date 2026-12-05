// A real push, end to end, in headless Chrome against a pod (make web devpod):
// Chrome subscribes through its push service (Google's, for Chrome), the pod
// sends a mention there, and the service worker shows it, but only while
// the app is out of view. It reaches the internet: run it only on purpose.
//   node scripts/push.mjs [http://127.0.0.1:8080]
import { launch, sleep } from "./cdp.mjs";
const app = process.argv[2] ?? "http://127.0.0.1:8080";
const b = await launch(app, "./shots/push", 9345);
const until = async (expr, ms = 8000) => { for (const end = Date.now() + ms; Date.now() < end; await sleep(200)) if (await b.evaluate(expr)) return true; return false; };
await b.size(1440, 1000);
// Grant notifications, as a person would by clicking Allow.
const ver = await (await fetch("http://127.0.0.1:9345/json/version")).json();
const bws = new WebSocket(ver.webSocketDebuggerUrl);
await new Promise((r) => bws.addEventListener("open", r, { once: true }));
let bseq = 0; const bpend = new Map();
bws.addEventListener("message", (e) => { const m = JSON.parse(e.data); if (m.id && bpend.has(m.id)) { bpend.get(m.id)(m); bpend.delete(m.id); } });
const bsend = (method, params = {}) => new Promise((res) => { const id = ++bseq; bpend.set(id, res); bws.send(JSON.stringify({ id, method, params })); });
console.log("grant:", JSON.stringify(await bsend("Browser.grantPermissions", { permissions: ["notifications"], origin: app })));

await b.send("Page.navigate", { url: app + "/login" });
await until(`!!document.querySelector('input[autocomplete~="username"]')`);
await b.evaluate(`(() => { for (const [s,v] of [['input[autocomplete~="username"]','ada'],['input[type="password"]','ada password']]) { const el=document.querySelector(s); el.focus(); Object.getOwnPropertyDescriptor(HTMLInputElement.prototype,"value").set.call(el,v); el.dispatchEvent(new Event("input",{bubbles:true})); } document.querySelector('form button[type="submit"]').click(); })()`);
await until(`location.pathname === "/" && !!document.querySelector("main article")`, 10000);
await b.evaluate(`navigator.serviceWorker.ready.then(() => true)`);
await b.send("Page.navigate", { url: app + "/settings" });
await until(`!!document.querySelector('button[aria-label="Notify me of mentions and replies"]:not([disabled])')`, 10000);
const section = () => b.evaluate(`[...document.querySelectorAll("main section")].find((s) => s.querySelector("h2")?.textContent === "Notifications")?.innerText.replace(/\\s+/g, " ")`);
console.log("before:", await section());
await b.evaluate(`document.querySelector('button[aria-label="Notify me of mentions and replies"]').click()`);
const on = await until(`document.querySelector('button[aria-label="Notify me of mentions and replies"]')?.dataset.state === "checked"`, 20000);
const toasts = await b.evaluate(`[...document.querySelectorAll("[data-sonner-toast]")].map((t) => t.innerText).join(" | ")`);
console.log("switched on:", on, "toasts:", toasts);
const ep = await b.evaluate(`navigator.serviceWorker.ready.then((r) => r.pushManager.getSubscription()).then((s) => s ? new URL(s.endpoint).host : "none")`);
console.log("push service:", ep);
await b.shot("settings-on");
let ok = false;
if (on) {
  // Away from the app: another tab in front.
  const { targetId } = await b.send("Target.createTarget", { url: "about:blank" });
  await sleep(500);
  console.log("app tab now:", await b.evaluate("document.visibilityState"));
  await sleep(500);
  // bob mentions ada.
  const login = await fetch(app + "/api/login", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ nick: "bob", password: "bob password" }) });
  const cookie = login.headers.getSetCookie().map((c) => c.split(";")[0]).join("; ");
  const post = await fetch(app + "/api/twts", { method: "POST", headers: { "Content-Type": "application/json", Cookie: cookie }, body: JSON.stringify({ text: "Pushed to you @ada", picked: { ada: app + "/~ada/twtxt.txt" } }) });
  console.log("bob posted:", post.status);
  let shown = [];
  for (let i = 0; i < 40 && shown.length === 0; i++) {
    await sleep(500);
    shown = await b.evaluate(`navigator.serviceWorker.ready.then((r) => r.getNotifications()).then((ns) => ns.map((n) => ({ title: n.title, body: n.body, tag: n.tag, url: n.data?.url, icon: n.icon })))`);
  }
  console.log("notifications shown:", JSON.stringify(shown));
  ok = shown.length === 1 && shown[0].title.endsWith("mentioned you");
  await b.send("Target.closeTarget", { targetId });
  await sleep(500);
  // Back in view: bob mentions again, and nothing new shows.
  console.log("app tab now:", await b.evaluate("document.visibilityState"));
  await b.evaluate(`navigator.serviceWorker.ready.then((r) => r.getNotifications()).then((ns) => ns.forEach((n) => n.close()))`);
  await fetch(app + "/api/twts", { method: "POST", headers: { "Content-Type": "application/json", Cookie: cookie }, body: JSON.stringify({ text: "While you look @ada", picked: { ada: app + "/~ada/twtxt.txt" } }) });
  await sleep(6000);
  const inView = await b.evaluate(`navigator.serviceWorker.ready.then((r) => r.getNotifications()).then((ns) => ns.map((n) => n.title))`);
  console.log("while in view:", JSON.stringify(inView));
  ok &&= inView.length === 0;
  // Turn it off again.
  await b.evaluate(`document.querySelector('button[aria-label="Notify me of mentions and replies"]').click()`);
  console.log("switched off:", await until(`document.querySelector('button[aria-label="Notify me of mentions and replies"]')?.dataset.state === "unchecked"`, 10000));
}
console.log("errors:", b.errors.slice(0, 3), "csp:", b.violations);
bws.close();
b.close();
console.log(ok ? "ok: pushed while away, quiet while in view" : "FAIL");
process.exit(ok ? 0 : 1);
