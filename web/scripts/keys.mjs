// Keyboard-only walkthrough of the mock prototype: real key events in
// headless Chrome, checking where focus and the URL end up after each step.
//   npm run dev:mock -- --port 5179   (in another terminal)
//   node scripts/keys.mjs http://127.0.0.1:5179 shots
import { dark, launch, sleep } from "./cdp.mjs";

const [app = "http://127.0.0.1:5179", out = "./shots"] = process.argv.slice(2);
// Real scrollbars, so a scroll lock that shifts the page would show.
process.env.SCROLLBARS ??= "1";
const b = await launch(app, `${out}/keys`, 9334);
const { key, evaluate } = b;
const CMD = process.platform === "darwin" ? 4 : 2; // Meta on macOS, else Ctrl

// What has focus, in words.
const focused = () =>
  evaluate(`(() => {
    const el = document.activeElement;
    if (!el || el === document.body) return "body";
    const role = el.getAttribute("role") || el.tagName.toLowerCase();
    const name = el.getAttribute("aria-label") || el.getAttribute("placeholder") || el.textContent.trim().replace(/\\s+/g, " ").slice(0, 50);
    const hash = el.closest("[data-hash]")?.getAttribute("data-hash");
    return role + ' "' + name + '"' + (hash ? " #" + hash : "") + (el.matches(":focus-visible") ? "" : " (no ring)");
  })()`);
const path = () => evaluate("location.pathname + location.search");
const dialog = () => evaluate(`document.querySelector('[role=dialog]')?.getAttribute("aria-label") || document.querySelector('[role=dialog] h2')?.textContent || null`);

const results = [];
// The frame never moves: the center column's left edge, at the start.
const frameX = () => evaluate(`document.querySelector("main").getBoundingClientRect().left`);
let frame0;
async function step(label, fn, expect) {
  await fn();
  await sleep(350);
  const s = { label, path: await path(), focus: await focused(), dialog: await dialog() };
  const x = await frameX();
  frame0 ??= x;
  const problem = (expect ? expect(s) : null) ?? (Math.abs(x - frame0) > 0.5 ? `the frame moved ${(x - frame0).toFixed(1)}px` : null);
  results.push({ ...s, problem });
  console.log(`${problem ? "✗" : "✓"} ${label.padEnd(34)} ${s.path.padEnd(22)} ${s.focus}${s.dialog ? `  [dialog: ${s.dialog}]` : ""}${problem ? `\n    ${problem}` : ""}`);
}
const tabs = async (n) => {
  for (let i = 0; i < n; i++) await key("Tab");
};

try {
  await b.size(1440, 900);
  await b.go("/", dark);

  // Tab order from the top of the page.
  const order = [];
  for (let i = 0; i < 16; i++) {
    await key("Tab");
    order.push(await focused());
  }
  console.log(`Tab order from the top:\n  ${order.join("\n  ")}\n`);

  await b.go("/", dark);
  await step("j selects and focuses the first twt", () => key("j"), (s) => (s.focus.startsWith("article") ? null : "focus did not move to the row"));
  await step("j j moves down", async () => { await key("j"); await key("j"); }, (s) => (s.focus.startsWith("article") ? null : "focus lost"));
  await step("k moves back up", () => key("k"), (s) => (s.focus.startsWith("article") ? null : "focus lost"));
  await step("Tab goes into the row's actions", () => key("Tab"), (s) => (s.focus.startsWith("button") || s.focus.startsWith("a ") ? null : "expected a control inside the row"));
  await step("Shift+Tab returns to the row", () => key("Tab", 8), (s) => (s.focus.startsWith("article") ? null : "expected the row"));
  await step("Enter opens the conversation", () => key("Enter"), (s) => (s.path.startsWith("/t/") ? null : "did not open"));
  await step("j/k move within the thread", async () => { await key("j"); await key("k"); }, (s) => (s.focus.startsWith("article") ? null : "thread row not focused"));
  await step("t switches to flat", () => key("t"), (s) => (s.focus.startsWith("article") ? null : "focus lost on layout switch"));
  await step("t back to the tree", () => key("t"), (s) => (s.focus.startsWith("article") ? null : "focus lost on layout switch"));
  await step("r opens the reply composer", () => key("r"), (s) => (s.dialog && s.focus.startsWith("textarea") ? null : "composer or its focus missing"));
  await step("Esc closes it, focus comes back", () => key("Escape"), (s) => (!s.dialog && s.focus.startsWith("article") ? null : "focus not restored to the twt"));
  await step("Esc goes back to the timeline", () => key("Escape"), (s) => (s.path === "/" ? null : "did not go back"));
  await step("…with the same twt focused", async () => {}, (s) => (s.focus.startsWith("article") ? null : "selection not restored"));
  await step("n opens a new twt", () => key("n"), (s) => (s.dialog && s.focus.startsWith("textarea") ? null : "composer or its focus missing"));
  await step("type, then @ completion opens", async () => {
    for (const c of "hi @pro") await key(c);
    await sleep(500);
  }, (s) => (s.focus.startsWith("textarea") ? null : "textarea lost focus"));
  await step("Esc closes the suggestions only", () => key("Escape"), (s) => (s.dialog ? null : "the composer closed too"));
  await step("Esc closes the composer", () => key("Escape"), (s) => (!s.dialog ? null : "still open"));
  await step("account menu opens from the keyboard", async () => {
    await evaluate(`[...document.querySelectorAll("button")].find((x) => x.textContent.includes("your account")).focus(); true`);
    await key("Enter");
  }, (s) => (s.focus.startsWith("menuitem") ? null : "menu not open or not focused"));
  await step("Esc closes it", () => key("Escape"), (s) => (s.focus.includes("your account") ? null : "focus not back on the button"));
  await step("? opens shortcuts", () => key("?", 8), (s) => (s.dialog ? null : "no dialog"));
  await step("Esc closes shortcuts", () => key("Escape"), (s) => (!s.dialog ? null : "still open"));
  await step("⌘K opens commands", () => key("k", CMD), (s) => (s.dialog && s.focus.includes("Go to, do") ? null : "palette input not focused"));
  await step("type a view and Enter", async () => {
    for (const c of "mentions") await key(c);
    await key("Enter");
    await sleep(400);
  }, (s) => (s.path === "/mentions" ? null : "palette did not navigate"));
  await step("2 goes to a view by number", () => key("2"), (s) => (s.path !== "/mentions" || s.focus ? null : "no change"));
  await step("1 back to the timeline", () => key("1"), (s) => (s.path === "/" ? null : "did not go home"));
  // Live twts: the list mustn't jump; the pill counts them, a live region
  // says so, and "." brings them in from the top.
  await b.go("/", dark);
  await evaluate("scrollTo(0, 900); true");
  await sleep(500);
  const firstBefore = await evaluate(`document.querySelector("main article")?.dataset.hash`);
  const anchor = await evaluate(`(() => { const a = [...document.querySelectorAll("main article")].find((e) => e.getBoundingClientRect().top > 80); return { hash: a.dataset.hash, top: Math.round(a.getBoundingClientRect().top) }; })()`);
  const pillText = `[...document.querySelectorAll("main button")].find((x) => /new twts?$/.test(x.textContent.trim()))?.textContent.trim() ?? null`;
  let live = {};
  await step(
    "twts arrive while scrolled down",
    async () => {
      await evaluate("__twtxterMock.arrive(); true");
      await sleep(300);
      await evaluate("__twtxterMock.arrive(); true");
      await sleep(900);
      live = await evaluate(`({ top: Math.round(document.querySelector('main article[data-hash="${anchor.hash}"]').getBoundingClientRect().top), pill: ${pillText}, said: document.querySelector('[aria-live="polite"]')?.textContent ?? "" })`);
    },
    () =>
      !/^[2-9] new twts$/.test(live.pill ?? "")
        ? `pill says ${live.pill}`
        : Math.abs(live.top - anchor.top) > 1
          ? `the list jumped ${live.top - anchor.top}px`
          : live.said !== live.pill
            ? `screen readers hear "${live.said}"`
            : null,
  );
  await step(
    ". shows them, from the top",
    async () => {
      await key(".");
      await sleep(1500);
      live = await evaluate(`({ y: Math.round(scrollY), pill: ${pillText}, first: document.querySelector("main article")?.dataset.hash })`);
    },
    () => (live.y > 5 ? `not at the top (${live.y})` : live.pill ? "pill still there" : live.first === firstBefore ? "list not refreshed" : null),
  );
  // A marks read all that a view shows: the bars beside twts, and the dots
  // of conversations, which count the twts of people not followed too.
  const unread = () => evaluate(`document.querySelectorAll("main article .bg-unread").length`);
  const said = () => evaluate(`[...document.querySelectorAll("[data-sonner-toast]")].map((t) => t.textContent.trim()).join(" | ")`);
  for (const view of ["/", "/conversations", "/unread", "/mentions", "/pod", "/bookmarks", "/search?q=the", "/f/2"]) {
    await b.go(view, dark);
    await evaluate("document.activeElement.blur(); true"); // the search box
    const had = await unread();
    let left;
    await step(
      `A marks ${view} read`,
      async () => {
        await key("A", 8);
        await sleep(1200);
        left = await unread();
      },
      () => (!had ? "nothing unread to begin with" : left ? `${left} of ${had} still unread` : null),
    );
  }
  await b.go("/conversations", dark);
  const dotted = `[...document.querySelectorAll("main article[data-hash]")].filter((a) => a.querySelector('[title$=" unread"]')).map((a) => a.dataset.hash)`;
  const conv = (await evaluate(dotted))[0];
  let toast;
  await step(
    "A marks an open conversation read",
    async () => {
      await evaluate(`document.querySelector('main article[data-hash="${conv}"]').click(); true`);
      await sleep(1000);
      await key("A", 8);
      await sleep(600);
      toast = await said();
      await key("Escape");
      await sleep(1200);
    },
    (s) => (s.path !== "/conversations" ? "did not go back" : /^Marked \d+ as read/.test(toast) ? null : `said "${toast}"`),
  );
  let dots;
  await step("…and its dot is gone", async () => { dots = await evaluate(dotted); }, () => (conv && !dots.includes(conv) ? null : "still there"));
  // f, m and d on the selected twt: its author goes from the timeline, and
  // Undo brings them back; a twt of yours goes once confirmed. j carries on
  // from where the twt was.
  const rowsNow = () => evaluate(`[...document.querySelectorAll("main article[data-hash]")].map((a) => ({ hash: a.dataset.hash, nick: a.querySelector('a[href^="/f/"]')?.textContent.trim(), selected: a === document.activeElement }))`);
  const undo = () => evaluate(`[...document.querySelectorAll("[data-sonner-toast] button")].find((x) => x.textContent === "Undo")?.click() ?? true`);
  for (const [k, word] of [["f", "Unfollowed"], ["m", "Muted"]]) {
    await b.go("/", dark);
    for (let i = 0; i < 6; i++) await key("j");
    const was = await rowsNow();
    const i = was.findIndex((r) => r.selected);
    const { nick } = was[i];
    const next = was.slice(i + 1).find((r) => r.nick !== nick);
    let said1, gone, after;
    await step(
      `${k} on a twt by ${nick}`,
      async () => {
        await key(k);
        await sleep(1500);
        said1 = await said();
        gone = !(await rowsNow()).some((r) => r.nick === nick);
        await key(k); // nothing is selected: nobody else goes
        await sleep(600);
        after = await said();
      },
      () => (!said1.includes(`${word} ${nick}`) ? `said "${said1}"` : !gone ? "their twts are still there" : after !== said1 ? `pressed again: "${after}"` : null),
    );
    let at;
    await step("…j goes on from there", async () => { await key("j"); at = (await rowsNow()).find((r) => r.selected)?.hash; }, () => (at === next.hash ? null : `at ${at}, not ${next.hash}`));
    await step("…and Undo brings them back", async () => { await undo(); await sleep(1500); after = await rowsNow(); }, () => (after.some((r) => r.nick === nick) ? null : "still gone"));
  }
  // N names the author of the selected twt, which keeps the focus after.
  await b.go("/", dark);
  for (let i = 0; i < 6; i++) await key("j");
  const by = (await rowsNow()).find((r) => r.selected);
  const field = () => evaluate(`document.querySelector("[role=dialog] input")?.value`);
  let value;
  await step(`N on a twt by ${by.nick}`, async () => { await key("N", 8); value = await field(); }, (s) => (s.dialog !== `Rename ${by.nick}` || !s.focus.startsWith("input") ? "no dialog, or its field isn't focused" : value === by.nick ? null : `the field has "${value}"`));
  let named;
  await step(
    "…takes the name typed over theirs",
    async () => {
      for (const c of "pal") await key(c);
      await key("Enter");
      await sleep(1500);
      named = await rowsNow();
    },
    (s) => (s.dialog ? "still asking" : named.some((r) => r.nick === by.nick) ? "their own nick is still there" : !named.some((r) => r.nick === "pal") ? "nobody has the name" : s.focus.includes(by.hash) ? null : "not back on the twt"),
  );
  await b.go("/", dark);
  await key("j");
  await step("N on your twt does nothing", () => key("N", 8), (s) => (s.dialog ? "it asks" : null));
  const mine = (await rowsNow()).find((r) => r.selected).hash;
  await step("d on your twt asks first", () => key("d"), (s) => (s.dialog && s.focus.includes("Cancel") ? null : "no question, or Cancel isn't focused"));
  await step("Enter there cancels", () => key("Enter"), (s) => (!s.dialog && s.focus.includes(mine) ? null : "not back on the twt"));
  let kept;
  await step(
    "Delete deletes it",
    async () => {
      await key("d");
      await key("Tab");
      await key("Enter");
      await sleep(1500);
      kept = (await rowsNow()).some((r) => r.hash === mine);
    },
    (s) => (s.dialog ? "still asking" : kept ? "still there" : null),
  );
  await key("j");
  await step("d on someone else's does nothing", () => key("d"), (s) => (s.dialog ? "it asks" : null));
  await step("/ goes to search", () => key("/"), (s) => (s.path.startsWith("/search") && s.focus.startsWith("input") ? null : "search input not focused"));
  // A twt on its own: Esc shows the conversation again before it leaves.
  await b.go("/t/kxajm5ta34ro", dark);
  const alone = () => evaluate(`!!document.querySelector('nav[aria-label="Where this branch starts"]')`);
  const on = () => evaluate(`document.activeElement === document.querySelector('main article[aria-current="true"]') ? document.activeElement.innerText : ""`);
  let zoomed, twt;
  const look = async () => { await sleep(400); zoomed = await alone(); twt = await on(); };
  await step("z shows a reply on its own", async () => { await key("z"); await look(); }, () => (!zoomed ? "not zoomed" : twt.includes("Latest master") ? null : "focus not on it"));
  await step("Esc shows the conversation again", async () => { await key("Escape"); await look(); }, (s) => (zoomed ? "still zoomed" : !s.path.startsWith("/t/") ? "left the conversation" : twt.includes("Latest master") ? null : "focus not on it"));
  await step("its menu does as z does", async () => {
    await evaluate(`document.activeElement.querySelector('[aria-label="More actions"]').focus(); true`);
    await key("Enter");
    await key("Enter");
    await look();
  }, () => (!zoomed ? "not zoomed" : twt.includes("Latest master") ? null : "focus not on it"));
  await step("Esc works from there too", async () => { await key("Escape"); await look(); }, (s) => (zoomed ? "still zoomed" : s.path.startsWith("/t/") ? null : "left the conversation"));
  // A dialog that closes on Escape is gone before the thread's own Escape
  // sees the key: it must close the image, not leave the conversation.
  await b.go("/", dark);
  await evaluate(`document.querySelector('main article[data-hash="igawrtqhx5so"]').click(); true`);
  await sleep(600);
  await step("an image opens in its conversation", () => evaluate(`(() => { const i = document.querySelector("main img[alt^=Sunset]"); (i.closest("button") ?? i).click(); return true })()`), (s) => (s.path.startsWith("/t/") && s.dialog ? null : "viewer did not open"));
  await step("Esc closes the image only", () => key("Escape"), (s) => (!s.dialog && s.path.startsWith("/t/") ? null : "left the conversation"));
  await step("Esc then goes back", () => key("Escape"), (s) => (s.path === "/" ? null : "did not go back"));
} finally {
  b.close();
}
const bad = results.filter((r) => r.problem);
console.log(bad.length ? `\n${bad.length} problem(s).` : "\nAll steps passed.");
if (b.errors.length) console.log(`\npage errors:\n${[...new Set(b.errors)].filter((e) => !e.includes("ServiceWorker")).slice(0, 10).join("\n")}`);
