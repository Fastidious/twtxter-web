// A small driver for headless Chrome over the DevTools protocol, shared by
// the screenshot and audit scripts. No dependencies: Node's WebSocket and
// fetch. CHROME= overrides the browser path.
import { spawn } from "node:child_process";
import { mkdirSync, rmSync, writeFileSync } from "node:fs";
import { join } from "node:path";

export const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
export const dark = { theme: "twtxter", mode: "dark" };
export const light = { theme: "twtxter", mode: "light" };

/** An expression that pastes a drawn image into whatever has focus. */
export const pasteImage = (w = 1200, h = 800, hue = 210) => `(async () => {
  const c = document.createElement("canvas"); c.width = ${w}; c.height = ${h};
  const g = c.getContext("2d");
  const grad = g.createLinearGradient(0, 0, 0, ${h});
  grad.addColorStop(0, "hsl(${hue} 65% 62%)"); grad.addColorStop(1, "hsl(${hue + 40} 60% 28%)");
  g.fillStyle = grad; g.fillRect(0, 0, ${w}, ${h});
  const blob = await new Promise((r) => c.toBlob(r, "image/png"));
  const dt = new DataTransfer(); dt.items.add(new File([blob], "pasted.png", { type: "image/png" }));
  document.activeElement.dispatchEvent(new ClipboardEvent("paste", { clipboardData: dt, bubbles: true, cancelable: true }));
  return true;
})()`;

export async function launch(app, out, port = 9333) {
  const chromePath = process.env.CHROME ?? "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
  mkdirSync(out, { recursive: true });
  // A fresh profile each run: a stale one keeps an old mock service worker.
  const profile = join(out, ".profile");
  rmSync(profile, { recursive: true, force: true });
  // A Chrome already on the port would be driven instead of this one.
  const taken = await fetch(`http://127.0.0.1:${port}/json/version`).then(
    () => true,
    () => false,
  );
  if (taken) throw new Error(`port ${port} is taken: another Chrome is still running there`);
  const chrome = spawn(chromePath, [
    "--headless=new",
    `--remote-debugging-port=${port}`,
    `--user-data-dir=${profile}`,
    "--no-first-run",
    // SCROLLBARS=1 keeps them, to check that nothing shifts when they change.
    ...(process.env.SCROLLBARS ? [] : ["--hide-scrollbars"]),
    "--force-color-profile=srgb",
    "about:blank",
  ]);
  // However the run ends, its Chrome goes with it.
  process.on("exit", () => chrome.kill("SIGKILL"));

  let ws;
  for (let i = 0; i < 50 && !ws; i++) {
    try {
      const list = await (await fetch(`http://127.0.0.1:${port}/json/list`)).json();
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
  // What the page's Content-Security-Policy refused, from Chrome's log.
  const violations = [];
  ws.addEventListener("message", (e) => {
    const m = JSON.parse(e.data);
    if (m.id && pending.has(m.id)) {
      pending.get(m.id)(m);
      pending.delete(m.id);
    } else if (m.method === "Runtime.exceptionThrown") {
      errors.push(m.params.exceptionDetails.exception?.description ?? m.params.exceptionDetails.text);
    } else if (m.method === "Log.entryAdded" && /Content Security Policy/i.test(m.params.entry.text)) {
      violations.push(m.params.entry.text);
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
  const evaluate = async (expr) => {
    const r = await send("Runtime.evaluate", { expression: expr, awaitPromise: true, returnByValue: true });
    if (r.exceptionDetails) throw new Error(r.exceptionDetails.exception?.description ?? r.exceptionDetails.text);
    return r.result?.value;
  };
  await send("Page.enable");
  await send("Runtime.enable");
  await send("Log.enable");

  const b = {
    send,
    evaluate,
    errors,
    violations,
    async size(width, height, mobile = false) {
      await send("Emulation.setDeviceMetricsOverride", { width, height, deviceScaleFactor: 2, mobile });
      // A touch screen, so (pointer: coarse) and (hover: none) apply as on a phone.
      await send("Emulation.setTouchEmulationEnabled", { enabled: mobile, maxTouchPoints: mobile ? 5 : 1 });
    },
    // Opens path with a theme and mode; mock settings persist in localStorage.
    async go(path, look = dark) {
      await send("Page.navigate", { url: `${app}/` });
      await sleep(600);
      // Drafts (sessionStorage) would carry from one scene into the next.
      await evaluate(`sessionStorage.clear(); localStorage.setItem("twtxter.look", ${JSON.stringify(JSON.stringify(look))});
        localStorage.setItem("twtxter.mock.settings", ${JSON.stringify(JSON.stringify({ ...look, ...(look.extra ?? {}) }))}); true`);
      await send("Page.navigate", { url: app + path });
      await b.settle();
    },
    async settle() {
      for (let i = 0; i < 40; i++) {
        await sleep(150);
        if (await evaluate(`!!document.querySelector("main article, main h1") && !document.querySelector('[aria-busy="true"], [role=status]')`)) break;
      }
      await sleep(700);
    },
    async key(k, mods = 0) {
      const named = { Enter: "\r", Tab: "\t", " ": " " };
      // Real keyboards always send a code, and tinykeys ignores events without one.
      const punct = { " ": "Space", "?": "Slash", "/": "Slash", ":": "Semicolon", ";": "Semicolon", "@": "Digit2", ".": "Period", ",": "Comma", "-": "Minus" };
      const code = punct[k] ?? (/^[0-9]$/.test(k) ? `Digit${k}` : /^[a-z]$/i.test(k) ? `Key${k.toUpperCase()}` : k);
      const text = k.length === 1 ? k : named[k];
      const vk = { Enter: 13, Tab: 9, Escape: 27, ArrowDown: 40, ArrowUp: 38, ArrowLeft: 37, ArrowRight: 39, " ": 32 }[k];
      await send("Input.dispatchKeyEvent", { type: "keyDown", key: k, code, text, modifiers: mods, windowsVirtualKeyCode: vk });
      await send("Input.dispatchKeyEvent", { type: "keyUp", key: k, code, modifiers: mods, windowsVirtualKeyCode: vk });
      await sleep(250);
    },
    async shot(name) {
      const { data } = await send("Page.captureScreenshot", { format: "png" });
      writeFileSync(join(out, `${name}.png`), Buffer.from(data, "base64"));
    },
    close() {
      ws.close();
      chrome.kill();
    },
  };
  return b;
}
