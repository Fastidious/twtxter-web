// Screenshots of the mock prototype in headless Chrome, for design review.
// Until the Playwright suite lands (M3):
//   npm run dev:mock -- --port 5179   (in another terminal)
//   node scripts/shots.mjs http://127.0.0.1:5179 shots [only-these-names...]
import { dark, launch, light, pasteImage, sleep } from "./cdp.mjs";

const [app = "http://127.0.0.1:5179", out = "./shots", ...only] = process.argv.slice(2);
const b = await launch(app, out);
const { size, go, key, evaluate } = b;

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
  "1440-composer-images-dark": async () => {
    await size(1440, 900);
    await go("/?scenario=quiet", dark);
    await key("n");
    await sleep(400);
    await evaluate(pasteImage(1600, 1000, 210));
    await evaluate(pasteImage(900, 1200, 330));
    await sleep(2000);
  },
  "390-composer-images-light": async () => {
    await size(390, 844, true);
    await go("/?scenario=quiet", light);
    await key("n");
    await sleep(400);
    await evaluate(pasteImage(1200, 900, 20));
    await sleep(2000);
  },
  "1440-pill-dark": async () => {
    await size(1440, 900);
    await go("/", dark);
    await evaluate("scrollTo(0, 700); __twtxterMock.arrive(); __twtxterMock.arrive(); __twtxterMock.arrive(); true");
    await sleep(900);
  },
  "390-pill-light": async () => {
    await size(390, 844, true);
    await go("/", light);
    await evaluate("scrollTo(0, 500); __twtxterMock.arrive(); true");
    await sleep(900);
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
  "390-crumbs-light": async () => { await size(390, 844, true); await go("/t/44lyqxkzpfbf", light); await evaluate("scrollTo(0,0); true"); await sleep(400); },
  "320-crumbs-light": async () => { await size(320, 700, true); await go("/t/44lyqxkzpfbf", light); await evaluate("scrollTo(0,0); true"); await sleep(400); },
  "390-more-row-light": async () => {
    await size(390, 844, true);
    await go("/t/44lyqxkzpfbf", light);
    const root = await evaluate(`fetch("/api/threads/44lyqxkzpfbf").then((r) => r.json()).then((t) => t.root)`);
    await go(`/t/${root}`, light);
    await evaluate(`[...document.querySelectorAll("button")].find((b) => b.textContent.includes("in this branch"))?.scrollIntoView({ block: "center" }); true`);
    await sleep(500);
  },
  "390-timeline-light": async () => { await size(390, 844, true); await go("/", light); await setLook(light); },
};

try {
  for (const [name, run] of Object.entries(scenes)) {
    if (only.length && !only.some((o) => name.includes(o))) continue;
    await run();
    await b.shot(name);
    console.log("wrote", name);
  }
} finally {
  if (b.errors.length) console.log(`page errors:\n${[...new Set(b.errors)].slice(0, 20).join("\n")}`);
  b.close();
}
