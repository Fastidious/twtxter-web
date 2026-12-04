// Screenshots of the mock prototype through headless Chrome's DevTools
// protocol, for design review. No dependencies: Node's WebSocket and fetch.
// Until the Playwright suite lands (M3):
//   npm run dev:mock -- --port 5179   (in another terminal)
//   node scripts/shots.mjs http://127.0.0.1:5179 shots [only-these-names...]
// CHROME= overrides the browser path.
import { spawn } from "node:child_process";
import { mkdirSync, rmSync, writeFileSync } from "node:fs";
import { join } from "node:path";

const [app = "http://127.0.0.1:5179", out = "./shots", ...only] = process.argv.slice(2);
const CHROME = process.env.CHROME ?? "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
const PORT = 9333;
mkdirSync(out, { recursive: true });
rmSync(join(out, ".profile"), { recursive: true, force: true });

const chrome = spawn(CHROME, [
  "--headless=new",
  `--remote-debugging-port=${PORT}`,
  `--user-data-dir=${join(out, ".profile")}`,
  "--no-first-run",
  "--hide-scrollbars",
  "--force-color-profile=srgb",
  "about:blank",
]);
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

let ws;
for (let i = 0; i < 50 && !ws; i++) {
  try {
    const list = await (await fetch(`http://127.0.0.1:${PORT}/json/list`)).json();
    const page = list.find((t) => t.type === "page");
    if (page) ws = new WebSocket(page.webSocketDebuggerUrl);
  } catch {
    await sleep(200);
  }
}
await new Promise((r) => ws.addEventListener("open", r, { once: true }));
let seq = 0;
const pending = new Map();
const errors = [];
ws.addEventListener("message", (e) => {
  const m = JSON.parse(e.data);
  if (m.id && pending.has(m.id)) {
    pending.get(m.id)(m);
    pending.delete(m.id);
  } else if (m.method === "Runtime.exceptionThrown") {
    errors.push(m.params.exceptionDetails.exception?.description ?? m.params.exceptionDetails.text);
  } else if (m.method === "Runtime.consoleAPICalled" && m.params.type === "error") {
    errors.push(m.params.args.map((a) => a.value ?? a.description).join(" "));
  }
});
const send = (method, params = {}) =>
  new Promise((resolve, reject) => {
    const id = ++seq;
    pending.set(id, (m) => (m.error ? reject(new Error(`${method}: ${m.error.message}`)) : resolve(m.result)));
    ws.send(JSON.stringify({ id, method, params }));
  });
const evaluate = async (expr) => (await send("Runtime.evaluate", { expression: expr, awaitPromise: true, returnByValue: true })).result?.value;
await send("Page.enable");
await send("Runtime.enable");

async function size(width, height, mobile = false) {
  await send("Emulation.setDeviceMetricsOverride", { width, height, deviceScaleFactor: 2, mobile });
}
async function go(path, look) {
  await send("Page.navigate", { url: `${app}/` });
  await sleep(600);
  await evaluate(`localStorage.setItem("twtxter.look", ${JSON.stringify(JSON.stringify(look))});
    localStorage.setItem("twtxter.mock.settings", ${JSON.stringify(JSON.stringify({ ...look, ...(look.extra ?? {}) }))}); true`);
  await send("Page.navigate", { url: app + path });
  for (let i = 0; i < 40; i++) {
    await sleep(150);
    if (await evaluate(`!!document.querySelector("main article, main h1") && !document.querySelector('[aria-busy="true"], [role=status]')`)) break;
  }
  await sleep(700);
}
async function key(k, mods = 0) {
  const code = k.length === 1 ? `Key${k.toUpperCase()}` : k;
  const text = k.length === 1 ? k : undefined;
  await send("Input.dispatchKeyEvent", { type: "keyDown", key: k, code, text, modifiers: mods });
  await send("Input.dispatchKeyEvent", { type: "keyUp", key: k, code, modifiers: mods });
  await sleep(250);
}
async function shot(name) {
  const { data } = await send("Page.captureScreenshot", { format: "png" });
  writeFileSync(join(out, `${name}.png`), Buffer.from(data, "base64"));
  console.log("wrote", name, errors.length ? `(${errors.length} errors)` : "");
}

const dark = { theme: "twtxter", mode: "dark" };
const light = { theme: "twtxter", mode: "light" };
// Settings live on the mock server too; the PUT keeps them in step for the session.
const setLook = (look) => evaluate(`fetch("/api/me/settings",{method:"PUT",headers:{"content-type":"application/json"},body:JSON.stringify(${JSON.stringify(look)})}).then(()=>true)`);

const scenes = {
  "1440-timeline-dark": async () => { await size(1440, 900); await go("/", dark); },
  "1440-thread-deep-dark": async () => { await size(1440, 900); await go("/t/44lyqxkzpfbf", dark); await sleep(900); },
  "1440-thread-flat-dark": async () => { await size(1440, 900); await go("/t/y5jmkzfyn23a", dark); await key("t"); await sleep(800); },
  "1440-back-to-timeline-dark": async () => {
    await size(1440, 900);
    await go("/", dark);
    for (let i = 0; i < 12; i++) await key("j");
    await sleep(500);
    const before = await evaluate("Math.round(scrollY)");
    await key("Enter");
    await sleep(900);
    const inThread = await evaluate("location.pathname");
    await key("Escape");
    await sleep(900);
    const after = await evaluate("Math.round(scrollY)");
    console.log(`scrollY before ${before}, opened ${inThread}, after back ${after}`);
  },
  "1440-timeline-light": async () => { await size(1440, 900); await go("/", light); await setLook(light); },
  "1440-thread-light": async () => { await size(1440, 900); await go("/t/y5jmkzfyn23a", light); await sleep(600); },
  "1440-conversations-dark": async () => { await size(1440, 900); await go("/conversations", dark); },
  "1440-reply-dark": async () => { await size(1440, 900); await go("/t/y5jmkzfyn23a", dark); await key("r"); await sleep(600); },
  "1440-help-dark": async () => { await size(1440, 900); await go("/", dark); await key("?", 8); },
  "1440-palette-dark": async () => { await size(1440, 900); await go("/", dark); await key("k", 4); await sleep(300); },
  "1440-profile-dark": async () => { await size(1440, 900); await go("/f/4", dark); },
  "1440-settings-dark": async () => { await size(1440, 900); await go("/settings", dark); },
  "1440-gruvbox-dark": async () => { const l = { theme: "gruvbox", mode: "dark" }; await size(1440, 900); await go("/t/44lyqxkzpfbf", l); await sleep(600); },
  "1440-catppuccin-light": async () => { const l = { theme: "catppuccin", mode: "light" }; await size(1440, 900); await go("/t/44lyqxkzpfbf", l); await sleep(600); },
  "1440-tokyonight-dark": async () => { const l = { theme: "tokyonight", mode: "dark" }; await size(1440, 900); await go("/", l); await setLook(l); await sleep(600); },
  "1024-timeline-dark": async () => { await size(1024, 800); await go("/", dark); },
  "390-timeline-dark": async () => { await size(390, 844, true); await go("/", dark); },
  "390-thread-dark": async () => { await size(390, 844, true); await go("/t/44lyqxkzpfbf", dark); await sleep(600); },
  "390-timeline-light": async () => { await size(390, 844, true); await go("/", light); await setLook(light); },
};

try {
  for (const [name, run] of Object.entries(scenes)) {
    if (only.length && !only.some((o) => name.includes(o))) continue;
    await run();
    await shot(name);
  }
} finally {
  if (errors.length) console.log("page errors:\n" + [...new Set(errors)].slice(0, 20).join("\n"));
  ws.close();
  chrome.kill();
}
