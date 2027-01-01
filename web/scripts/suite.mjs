// One suite for both backends: the reading flows, in headless Chrome, run
// the same way against the mock API (MSW) and a real pod. Both serve
// twtxter's fixture feeds to ada, so the checks look for the fixtures' words
// and shapes, never for hashes or ids, which differ between the two.
//   make dev-mock                     then  node scripts/suite.mjs http://127.0.0.1:5179
//   make web && make devpod           then  node scripts/suite.mjs http://127.0.0.1:8080
// SUITE_NICK and SUITE_PASSWORD sign in where the app asks (the real pod).
import { dark, launch, pasteImage, sleep } from "./cdp.mjs";

const [app = "http://127.0.0.1:5179", out = "./shots"] = process.argv.slice(2);
const nick = process.env.SUITE_NICK ?? "ada";
const password = process.env.SUITE_PASSWORD ?? `${nick} password`;
const b = await launch(app, `${out}/suite`, 9335);
const { evaluate } = b;
await b.size(1440, 1000);

const results = [];
const check = (name, ok, detail = "") => {
  results.push({ name, ok: !!ok, detail });
  console.log(`${ok ? "ok  " : "FAIL"}  ${name}${detail ? `  (${detail})` : ""}`);
};
const until = async (expr, ms = 8000) => {
  for (const end = Date.now() + ms; Date.now() < end; await sleep(150)) {
    if (await evaluate(expr)) return true;
  }
  return false;
};
const path = () => evaluate("location.pathname");
const articles = () => evaluate(`document.querySelectorAll("main article[data-hash]").length`);
const navText = (href) => evaluate(`document.querySelector('nav a[href="${href}"]')?.innerText.replace(/\\s+/g, " ") ?? ""`);
// Types into a React input as a person would.
const fill = (selector, value) =>
  evaluate(`(() => {
    const el = document.querySelector(${JSON.stringify(selector)});
    if (!el) return false;
    el.focus();
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value").set.call(el, ${JSON.stringify(value)});
    el.dispatchEvent(new Event("input", { bubbles: true }));
    return true;
  })()`);
const click = (expr) => evaluate(`(() => { const el = ${expr}; if (!el) return false; el.click(); return true; })()`);
// The first article whose text has these words.
const articleWith = (words) => `[...document.querySelectorAll("main article[data-hash]")].find((a) => a.innerText.includes(${JSON.stringify(words)}))`;

// Sign in, where the app asks: the real pod does, the mock is signed in.
const signIn = async (to = "/") => {
  await fill('input[autocomplete~="username"]', nick);
  await fill('input[type="password"]', password);
  await click(`document.querySelector('main button[type="submit"], form button[type="submit"]')`);
  return until(`${to}.test(location.pathname) && !!document.querySelector("main article")`, 10000);
};
await b.send("Page.navigate", { url: `${app}/` });
await until(`location.pathname === "/login" || !!document.querySelector("main article")`, 10000);
if ((await path()) === "/login") check("signs in", await signIn("/^\\/$/"));
// The mock is the API MSW's service worker answers; else it's a pod.
const real = !(await evaluate(`!!navigator.serviceWorker?.controller?.scriptURL.includes("mockServiceWorker")`));

// The timeline: newest first, every twt once.
await b.go("/", dark);
const tl = await evaluate(`(() => {
  const as = [...document.querySelectorAll("main article[data-hash]")];
  const times = as.map((a) => Date.parse(a.querySelector("time")?.getAttribute("datetime")));
  return { n: as.length, unique: new Set(as.map((a) => a.dataset.hash)).size, ordered: times.every((t, i) => i === 0 || t <= times[i - 1]) };
})()`);
check("timeline lists twts, newest first, each once", tl.n >= 20 && tl.unique === tl.n && tl.ordered, `${tl.n} twts`);

// The grouped timeline.
await b.go("/conversations", dark);
check("grouped timeline lists conversations", (await articles()) >= 10, `${await articles()} items`);

// Between the two, the header stays and the pill slides to the one picked,
// each time. It may only move by transform: that runs on the compositor, so
// drawing the page under it can't make it stutter.
await b.go("/", dark);
const slides = [];
for (const to of ["Conversations", "Latest", "Conversations", "Latest"]) {
  slides.push(
    await evaluate(`(async () => {
      const pill = document.querySelector('nav[aria-label="Timeline"] > span');
      const link = [...document.querySelectorAll('nav[aria-label="Timeline"] a')].find((a) => a.innerText === "${to}");
      link.click();
      await new Promise(requestAnimationFrame);
      const moves = pill.getAnimations({ subtree: true });
      const by = new Set(moves.flatMap((a) => a.effect.getKeyframes().flatMap(Object.keys)).filter((k) => !["offset", "computedOffset", "easing", "composite"].includes(k)));
      await new Promise((r) => setTimeout(r, 1000));
      const off = pill.children[1].getBoundingClientRect().left + 1 - link.getBoundingClientRect().left;
      return { ok: pill.isConnected && moves.length === 3 && [...by].join() === "transform" && Math.abs(off) < 1 && location.pathname === link.pathname, by: [...by].join(), off };
    })()`),
  );
}
check("the pill slides to the choice picked, every time", slides.every((s) => s.ok), slides.map((s) => `${s.by}, ${s.off.toFixed(1)}px off`).join("; "));

// A deep thread opens in the center column, and Back returns.
await b.go(`/search?q=${encodeURIComponent("Deep threads are fun")}`, dark);
const opened = await click(`${articleWith("Deep threads are fun")}?.querySelector("p")`);
// The thread opens zoomed into the twt's branch, its size above it.
const summary = `document.querySelector("main")?.innerText.match(/(\\d+) repl(?:y|ies) · (\\d+) (?:person|people)/)`;
const inThread = opened && (await until(`location.pathname.startsWith("/t/") && !!${summary}`));
const sizes = await evaluate(`${summary}?.slice(1).map(Number) ?? []`);
check("a deep thread opens in the center column", inThread && sizes[0] >= 5 && sizes[1] >= 3, `${sizes[0]} replies · ${sizes[1]} people`);
const branch = await evaluate(`["Ah, that explains why my old threads still work", "Deep threads are fun"].every((w) => document.querySelector("main").innerText.includes(w))`);
check("it shows the branch the twt is on", branch);
await b.key("Escape");
check("Back returns to the list", await until(`location.pathname === "/search"`));

// A reply on its own, from its menu: as wide as the twt that starts the
// conversation. Back shows the conversation again, then the list.
await b.go(`/search?q=${encodeURIComponent("Which version?")}`, dark);
await click(`${articleWith("Which version?")}?.querySelector("p")`);
const threadTwt = (words) => `[...document.querySelectorAll("main article")].find((a) => a.innerText.includes(${JSON.stringify(words)}))`;
const zoomedIn = `!!document.querySelector('nav[aria-label="Where this branch starts"]')`;
const topTwt = `document.querySelector("main article")`;
const width = (el) => evaluate(`Math.round(${el}?.querySelector(".twt-text")?.getBoundingClientRect().width ?? 0)`);
await until(`location.pathname.startsWith("/t/") && !!${threadTwt("Which version?")}`);
await sleep(500);
const [full, narrow] = [await width(topTwt), await width(threadTwt("Which version?"))];
await evaluate(`${threadTwt("Which version?")}.querySelector('[aria-label="More actions"]').focus(); true`);
await b.key("Enter");
const viewItem = `[...document.querySelectorAll("[role=menuitem]")].find((x) => x.textContent.startsWith("View twt by lyse"))`;
await until(`!!${viewItem}`);
await click(viewItem);
const viewed = await until(`${zoomedIn} && ${topTwt}?.innerText.includes("Which version?")`);
check("a reply's menu shows it at full width", viewed && narrow < full && (await width(topTwt)) === full, `${narrow} → ${await width(topTwt)} of ${full}`);
await b.key("Escape");
const whole = await until(`location.pathname.startsWith("/t/") && !${zoomedIn} && !!${threadTwt("Which version?")}`);
await b.key("Escape");
check("Back shows the conversation, then the list", whole && (await until(`location.pathname === "/search"`)));

// Back keeps the list where it was.
await b.go("/", dark);
await evaluate("window.scrollTo(0, 1400)");
await sleep(500);
const y0 = await evaluate("Math.round(scrollY)");
await click(`[...document.querySelectorAll("main article[data-hash]")].find((a) => { const r = a.getBoundingClientRect(); return r.top > 100 && r.bottom < innerHeight; })?.querySelector("p")`);
await until(`location.pathname.startsWith("/t/")`);
await sleep(400);
await b.key("Escape");
await until(`location.pathname === "/"`);
await sleep(800);
const y1 = await evaluate("Math.round(scrollY)");
check("Back restores the scroll position", Math.abs(y1 - y0) < 60, `${y0} → ${y1}`);

// The two xuus are told apart.
await b.go("/following", dark);
const xuus = await evaluate(`(() => {
  const links = [...document.querySelectorAll('main a[href^="/f/"]')].filter((a) => a.textContent.trim() === "xuu");
  const rows = links.map((a) => a.closest("li, article, [role=listitem], a + *, div")?.innerText.replace(/\\s+/g, " ") ?? "");
  return { feeds: new Set(links.map((a) => a.getAttribute("href"))).size, rows: new Set(rows).size };
})()`);
check("two feeds called xuu, told apart", xuus.feeds === 2 && xuus.rows === 2, JSON.stringify(xuus));
const ghost = await evaluate(`document.querySelector("main")?.innerText.match(/ghost[^]{0,80}/)?.[0].replace(/\\s+/g, " ") ?? ""`);
check("a feed that's gone says so", /gone/i.test(ghost), ghost);

// Mentions, and marking them read.
await b.go("/mentions", dark);
check("mentions list twts that mention ada", (await articles()) >= 1 && (await evaluate(`${articleWith("@ada")} !== undefined`)));
const before = await navText("/mentions");
await click(`document.querySelector('main button[aria-label="Mark all read"]')`);
const cleared = await until(`!/unread/.test(document.querySelector('nav a[href="/mentions"]')?.innerText ?? "")`);
check("marking mentions read clears their count", /unread/.test(before) && cleared, `${before} → ${await navText("/mentions")}`);
// Away and back, as a person would (the mock keeps its data in the page,
// so a reload would start it over; the Go tests check the pod keeps it).
await click(`document.querySelector('nav a[href="/following"]')`);
await until(`location.pathname === "/following"`);
await sleep(1500);
await click(`document.querySelector('nav a[href="/mentions"]')`);
await until(`location.pathname === "/mentions" && !!document.querySelector("main article")`);
await sleep(1500);
const marks = await evaluate(`[...document.querySelectorAll("main article[data-hash]")].filter((a) => /\\bUnread\\b/.test(a.innerText)).length`);
check("and they stay read", !/unread/.test(await navText("/mentions")) && marks === 0, `${marks} marked unread`);

// Unread: what every badge counts, in one list, however far down their own
// lists the twts are. One that's read keeps its place, on the way back from
// its conversation too, until the view is opened anew.
await b.go("/", dark);
await evaluate(`(async () => {
  let n = 0;
  for (const a of [...document.querySelectorAll("main article[data-hash]")].reverse()) {
    const t = await (await fetch("/api/twts/" + a.dataset.hash)).json();
    if (t.state.own || n === 3) continue;
    await fetch("/api/twts/" + a.dataset.hash + "/read", { method: "DELETE" });
    n++;
  }
  return true;
})()`);
const openUnread = async () => {
  await click(`document.querySelector('nav a[href="/unread"]')`);
  await until(`location.pathname === "/unread" && !!document.querySelector("main h1") && !document.querySelector('main [aria-busy="true"]')`);
  await sleep(600);
};
const rows = () => evaluate(`[...document.querySelectorAll("main article[data-hash]")].map((a) => a.dataset.hash)`);
const isUnread = (hash) => evaluate(`/\\bUnread\\b/.test(document.querySelector('main article[data-hash="${hash}"]')?.innerText ?? "")`);
const unreadNow = () =>
  evaluate(`(async () => {
    let n = 0;
    for (let next = ""; next !== undefined; ) {
      const p = await (await fetch("/api/unread" + (next && "?before=" + encodeURIComponent(next)))).json();
      n += p.items.length;
      next = p.next;
    }
    return { listed: n, counted: (await (await fetch("/api/counts")).json()).unread };
  })()`);
await openUnread();
const all = await rows();
const total = await unreadNow();
check(
  "Unread lists as many twts as its badge counts",
  total.listed >= 3 && total.listed === total.counted && (await navText("/unread")).includes(` ${total.counted} `),
  `${total.listed} listed, badge ${await navText("/unread")}`,
);
await b.key("j");
await until(`!/\\bUnread\\b/.test(document.querySelector('main article[data-hash="${all[0]}"]')?.innerText ?? "")`);
check("one that's read stays in its place", !(await isUnread(all[0])) && String(await rows()) === String(all), `${all.length} rows`);
await b.key("Enter");
const threadOpened = await until(`location.pathname === "/t/${all[0]}" && !!document.querySelector("main article")`);
await sleep(600);
await b.key("Escape");
await until(`location.pathname === "/unread" && !!document.querySelector("main article[data-hash]")`);
await sleep(800);
check("and is still there back from its conversation", threadOpened && String(await rows()) === String(all), `${(await rows()).length} rows`);
await click(`document.querySelector('nav a[href="/following"]')`);
await until(`location.pathname === "/following"`);
await openUnread();
check("opened anew, Unread leaves it out", !(await rows()).includes(all[0]) && (await rows()).length > 0);
await click(`document.querySelector('main button[aria-label="Mark all read"]')`);
const emptied = await until(`/Nothing unread/.test(document.querySelector("main")?.innerText ?? "") && !document.querySelector("main article")`);
const badges = [];
for (const to of ["/", "/unread", "/mentions", "/pod"]) if (/\d/.test(await navText(to))) badges.push(await navText(to));
check("marking Unread read clears every badge", emptied && !badges.length, badges.join(" | "));

// Discover, a feed page, search.
await b.go("/discover", dark);
check("discover suggests feeds the follows follow", await evaluate(`/zed/.test(document.querySelector("main")?.innerText ?? "")`));
await b.go("/", dark);
await click(`document.querySelector('main article[data-hash] header a[href^="/f/"]')`);
check("an author opens their feed", await until(`/^\\/f\\/\\d+/.test(location.pathname) && !!document.querySelector("main article[data-hash]")`));
await b.go("/search?q=twtxt", dark);
check("search finds twts", (await articles()) >= 1, `${await articles()} found`);
const words = await articles();
await b.go(`/search?q=${encodeURIComponent("#twtxt")}`, dark);
await until(`/match “#twtxt”/.test(document.querySelector("main")?.innerText ?? "")`);
const tagged = await evaluate(
  `[...document.querySelectorAll("main article[data-hash]")].map((a) => /#twtxt\\b/i.test(a.innerText))`,
);
check("a #tag finds only twts with it", tagged.length > 0 && tagged.length < words && tagged.every(Boolean), `${tagged.length} of ${words}`);
const month = new Date(Date.now() - 86400_000).toLocaleDateString("en-GB", { month: "long", year: "numeric" });
await b.go(`/search?q=${encodeURIComponent(month)}`, dark);
check("a date narrows to when, and says so", await until(`/twts? in ${month}/.test(document.querySelector("main")?.innerText ?? "")`));

// Reading depth: search across lines, a filter, a muted conversation, an
// archive, a feed opened by its address.
await b.go(`/search?q=${encodeURIComponent("line two three")}`, dark);
check("search finds words across a twt's lines", await until(`!!${articleWith("A multiline twt")}`));

// Moves within the app, as a link does: the mock's state lives in the
// page, so a reload would forget the filter or the mute being checked.
const nav = async (to) => {
  await evaluate(`history.pushState({}, "", ${JSON.stringify(to)}); dispatchEvent(new PopStateEvent("popstate")); true`);
  await b.settle();
};
const mainButton = (scope, label) => `[...(${scope})?.querySelectorAll("button") ?? []].find((x) => x.textContent.trim() === ${JSON.stringify(label)})`;
await b.go("/settings", dark);
await until(`!!document.querySelector("#filter-value")`);
await fill("#filter-value", "photography"); // a word, hidden: the defaults
await click(`document.querySelector('main form[aria-label="Add a filter"] button[type=submit]')`);
const filterRow = `[...document.querySelectorAll('main ul[aria-label="Your filters"] li')].find((li) => li.innerText.includes("photography"))`;
const filtered = await until(`!!${filterRow}`);
await nav("/search?q=sunset");
await until(`location.search === "?q=sunset" && !document.querySelector('[aria-busy="true"]')`);
await sleep(1200);
check("a filter hides the twts it matches", filtered && !(await evaluate(`!!${articleWith("sunset I shot")}`)));
await nav("/settings");
await until(`!!${filterRow}`);
await click(mainButton(filterRow, "Remove"));
await until(`!${filterRow}`);
await nav("/search?q=sunset");
check("and they come back without it", await until(`!!${articleWith("sunset I shot")}`));

await nav(`/search?q=${encodeURIComponent("Deep threads are fun")}`);
await until(`!!${articleWith("Deep threads are fun")}`);
await click(`${articleWith("Deep threads are fun")}?.querySelector("p")`);
await until(`location.pathname.startsWith("/t/") && !!document.querySelector("main article")`);
const bell = `document.querySelector('main header button[aria-label="Mute this conversation"]')`;
await until(`!!${bell}`);
await click(bell);
check("a conversation can be muted", await until(`${bell}?.getAttribute("aria-pressed") === "true"`));
await nav("/settings");
const mutedRow = `document.querySelector('main ul[aria-label="Muted conversations"] li')`;
const listed = await until(`!!${mutedRow}`);
await click(mainButton(mutedRow, "Unmute"));
check("settings list it, and unmute it", listed && (await until(`!${mutedRow}`)));

const feeds = await evaluate(`fetch("/api/following").then((r) => r.json()).then((l) => Object.fromEntries(l.map((i) => [i.feed.nick, i.feed])))`);
await b.go(`/f/${feeds.prologic?.id}`, dark);
await click(`[...document.querySelectorAll('main [role=radio]')].find((x) => x.textContent.trim() === "Archive")`);
check("a feed's archive loads", await until(`!!${articleWith("Archived twt 5 from long ago")}`, 15000));

await b.go("/discover", dark);
await fill('main input[aria-label="Feed address"]', feeds.lyse?.url ?? "");
await click(mainButton("document.querySelector('main')", "Open"));
check("a feed opens by its address", await until(`location.pathname === "/f/${feeds.lyse?.id}"`));

// Writing: a twt, a held one, a reply. Settings go to the pod, and to the
// mock's saved settings, which b.go rewrites.
const putSettings = (patch) =>
  evaluate(`(async () => {
    const s = (await (await fetch("/api/session")).json()).settings;
    const r = await fetch("/api/me/settings", { method: "PUT", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ ...s, ...${JSON.stringify(patch)} }) });
    return r.ok;
  })()`);
const fillArea = (selector, value) =>
  evaluate(`(() => {
    const el = document.querySelector(${JSON.stringify(selector)});
    if (!el) return false;
    el.focus();
    Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, "value").set.call(el, ${JSON.stringify(value)});
    el.dispatchEvent(new Event("input", { bubbles: true }));
    return true;
  })()`);
const dialogButton = (label) => `[...document.querySelectorAll('[role=dialog] button')].find((x) => x.textContent.trim().startsWith(${JSON.stringify(label)}))`;
const toastSays = (re) => `[...document.querySelectorAll("[data-sonner-toast]")].some((t) => ${re}.test(t.innerText))`;
const compose = async (text, button = "Post") => {
  await until(`!!document.querySelector("[role=dialog] textarea")`);
  await fillArea("[role=dialog] textarea", text);
  await sleep(200);
  return click(dialogButton(button));
};
const stamp = Date.now().toString(36);

await putSettings({ holdSeconds: 0 });
await b.go("/", { ...dark, extra: { holdSeconds: 0 } });
await b.key("n");
await compose(`A twt from the suite ${stamp}`);
check("posting puts the twt at the top of the timeline", await until(`document.querySelector("main article[data-hash]")?.innerText.includes("A twt from the suite ${stamp}")`));

// An image, pasted into the composer: uploaded, posted, and holding its
// shape in the list before it loads.
await b.go("/", { ...dark, extra: { holdSeconds: 0 } });
await b.key("n");
await until(`!!document.querySelector("[role=dialog] textarea")`);
await evaluate(`document.querySelector("[role=dialog] textarea").focus(); true`);
await evaluate(pasteImage(1200, 800));
await fillArea("[role=dialog] textarea", `An image from the suite ${stamp}`);
// The thumbnail is there, at full strength once its upload is done.
await until(`!!document.querySelector("[role=dialog] img.object-cover:not(.opacity-50)") && !document.querySelector('[role=dialog] [role=progressbar]')`, 15000);
await click(dialogButton("Post"));
const shaped = `(() => {
  const img = ${articleWith(`An image from the suite ${stamp}`)}?.querySelector("button > img");
  return !!img && img.parentElement.style.aspectRatio === "1200 / 800";
})()`;
check("a pasted image posts, holding its shape", await until(shaped, 15000));

await putSettings({ holdSeconds: 60 });
await b.go("/", { ...dark, extra: { holdSeconds: 60 } });
await b.key("n");
await compose(`A held twt ${stamp}`);
const held = await until(`${articleWith(`A held twt ${stamp}`)}?.innerText.includes("Posts in")`);
check("a held twt waits, with a countdown", held && (await evaluate(toastSays("/goes out when the hold ends/"))));
await click(`[...(${articleWith(`A held twt ${stamp}`)})?.querySelectorAll("button") ?? []].find((x) => x.textContent.trim() === "Post now")`);
check("Post now publishes it", await until(`${articleWith(`A held twt ${stamp}`)} && !${articleWith(`A held twt ${stamp}`)}.innerText.includes("Posts in")`));
await putSettings({ holdSeconds: 0 });

await b.go(`/search?q=${encodeURIComponent("Deep threads are fun")}`, { ...dark, extra: { holdSeconds: 0 } });
await click(`${articleWith("Deep threads are fun")}?.querySelector("p")`);
await until(`location.pathname.startsWith("/t/") && !!document.querySelector("main article")`);
await sleep(500);
await b.key("r");
const replying = await until(`/^Reply to /.test(document.querySelector("[role=dialog] textarea")?.placeholder ?? "")`);
// It quotes the twt it answers, as it will read: whom it addresses, the
// quote, then the text, so the box starts empty. A draft reopens that way.
const box = `document.querySelector("[role=dialog] textarea")`;
const chip = `document.querySelector("[role=dialog] figure")`;
const quoted = `/@lyse, re:\\s+Deep threads are fun/.test(${chip}?.innerText ?? "") && document.activeElement === ${box}`;
const starts = (await until(quoted)) && (await evaluate(`${box}.value === ""`));
await b.send("Input.insertText", { text: `Under the quote ${stamp}` });
await b.key("Escape");
await until(`!document.querySelector("[role=dialog]")`);
await b.key("r");
const reopened = (await until(quoted)) && (await evaluate(`${box}.value === "Under the quote ${stamp}"`));
await click(dialogButton("Reply"));
const under = await until(`${threadTwt(`Under the quote ${stamp}`)}?.innerText.replace(/\\s+/g, " ").includes("@lyse, re: Deep threads are fun")`);
check("a reply that quotes shows its mention above the quote", starts && reopened && under, JSON.stringify({ starts, reopened, under }));
// Without the quote the box starts with whom the reply addresses, the caret
// after it, and a comma typed there takes the place of the space after it.
await click(threadTwt("Deep threads are fun"));
await sleep(300);
await b.key("r");
await until(quoted);
await click(dialogButton("Remove quote"));
await until(`!${chip} && ${box}?.value !== ""`);
const lead = await evaluate(`${box}.selectionStart === ${box}.value.length ? ${box}.value : ""`);
await b.key(",");
await b.send("Input.insertText", { text: ` a reply from the suite ${stamp}` });
const written = `${lead.trimEnd()}, a reply from the suite ${stamp}`;
const typed = await evaluate(`${box}.value`);
check("a reply starts with its mention", lead === "@lyse " && typed === written, JSON.stringify(typed));
await click(dialogButton("Reply"));
check("a reply joins the thread", replying && (await until(`document.querySelector("main").innerText.includes(${JSON.stringify(written)})`)));

// Edited while on its own: a pod gives it a new hash, and it stays there.
await click(threadTwt(written));
await sleep(300);
await b.key("z");
await until(`${topTwt}?.innerText.includes(${JSON.stringify(written)})`);
await b.key("e");
await compose(`${written}, edited`, "Save");
await until(`!document.querySelector("[role=dialog]") && ${topTwt}?.innerText.includes(${JSON.stringify(`${written}, edited`)})`);
await sleep(1000); // the pod's word of the edit, and what it has fetched again
const stayed = await evaluate(`${zoomedIn} && ${topTwt}?.innerText.includes(${JSON.stringify(`${written}, edited`)})`);
await b.key("Escape");
const around = await until(`location.pathname.startsWith("/t/") && !${topTwt}?.innerText.includes(${JSON.stringify(written)})`);
const kept = await evaluate(`document.querySelector('main article[aria-current="true"]')?.innerText.includes(${JSON.stringify(`${written}, edited`)}) ?? false`);
check("an edited twt stays on its own, and is selected on the way back", stayed && around && kept, JSON.stringify({ stayed, around, kept }));

// A mention, from the menu on someone's page: a new twt that starts with it.
await b.go(`/f/${feeds.lyse?.id}`, { ...dark, extra: { holdSeconds: 0 } });
const pageMenu = `document.querySelector('main section button[aria-label="More"]')`;
await until(`!!${pageMenu}`);
await evaluate(`${pageMenu}.focus(); true`);
await b.key("Enter");
const mentionItem = `[...document.querySelectorAll("[role=menuitem]")].find((x) => x.textContent.trim() === "Mention lyse")`;
await until(`!!${mentionItem}`);
await click(mentionItem);
await until(`!!${box} && document.activeElement === ${box}`);
const first = await evaluate(`${box}?.selectionStart === ${box}?.value.length ? ${box}?.value : ""`);
await b.send("Input.insertText", { text: `mentioned by the suite ${stamp}` });
await click(dialogButton("Post"));
await until(`!document.querySelector("[role=dialog]")`);
await nav("/");
const mentioned = `${articleWith(`mentioned by the suite ${stamp}`)}`;
check(
  "a feed's menu starts a twt with their mention",
  first === "@lyse " && (await until(`!!${mentioned}?.querySelector('a[href="/f/${feeds.lyse?.id}"]')`)),
  JSON.stringify(first),
);

// Your feed, in settings.
await b.go("/settings", dark);
const address = await evaluate(`[...document.querySelectorAll("main h2")].some((h) => h.textContent === "Your feed") && document.querySelector("main code")?.textContent`);
check("settings show the feed's address", /\/twtxt\.txt$/.test(address ?? ""), address);
// An avatar, uploaded from settings, shows in the rail; then it's removed.
const setFile = (selector, expr) =>
  evaluate(`(async () => {
    const input = document.querySelector(${JSON.stringify(selector)});
    if (!input) return false;
    const dt = new DataTransfer(); dt.items.add(await ${expr});
    input.files = dt.files;
    input.dispatchEvent(new Event("change", { bubbles: true }));
    return true;
  })()`);
const drawn = `new Promise((r) => { const c = document.createElement("canvas"); c.width = 300; c.height = 200;
  const g = c.getContext("2d"); g.fillStyle = "hsl(30 70% 55%)"; g.fillRect(0, 0, 300, 200); g.fillStyle = "#222"; g.fillRect(120, 60, 60, 80);
  c.toBlob((b) => r(new File([b], "me.png", { type: "image/png" })), "image/png"); })`;
const avatarInput = 'main input[type=file][accept*="image/png"]';
await setFile(avatarInput, drawn);
const railAvatar = `[...document.querySelectorAll("button[aria-haspopup] img")].find((i) => i.closest("button").textContent.includes(${JSON.stringify(nick)}))?.getAttribute("src") ?? ""`;
check("an avatar uploads from settings", await until(toastSays("/Avatar saved/")) && (await until(`["/av/", "blob:"].some((p) => (${railAvatar}).startsWith(p))`)));
await click(`[...document.querySelectorAll("main button")].find((x) => x.textContent.trim() === "Remove" && x.closest("div")?.querySelector("input[type=file]"))`);
check("and is removed", await until(toastSays("/Avatar removed/")));
// Notifications: on a pod the switch works; the mock says why it can't.
const notif = `[...document.querySelectorAll("main section")].find((s) => s.querySelector("h2")?.textContent === "Notifications")`;
const sw = `${notif}?.querySelector('button[aria-label="Notify me of mentions and replies"]')`;
check(
  "settings offer notifications",
  await until(real ? `!!${sw} && !${sw}.disabled` : `!!${sw} && ${sw}.disabled && ${notif}.innerText.includes("prototype")`),
);
await fillArea("#profile-description", `Described by the suite ${stamp}`);
await click(`[...document.querySelectorAll("main button")].find((x) => x.textContent.trim() === "Save profile")`);
check("the profile saves", await until(toastSays("/Profile saved/")));
// The feed's "# client" line, turned off and on again.
const clientSwitch = `document.querySelector('main button[aria-label="Name the client in your feed"]')`;
const clientIs = (on) =>
  until(
    `fetch("/api/me/profile").then((r) => r.json()).then((p) => p.stampClient === ${on} && ${clientSwitch}?.getAttribute("aria-checked") === "${on}")`,
  );
const named = await clientIs(true);
await click(clientSwitch);
const unnamed = await clientIs(false);
await click(clientSwitch);
check("naming the client in the feed turns off and on", named && unnamed && (await clientIs(true)));
await click(`[...document.querySelectorAll("main button")].find((x) => x.textContent.trim() === "Add domain")`);
await until(`!!document.querySelector('[role=dialog] input[placeholder="feed.example.com"]')`);
await fill('[role=dialog] input[placeholder="feed.example.com"]', `${stamp}.example.org`);
await click(`[...document.querySelectorAll('[role=dialog] button[type="submit"]')][0]`);
const row = `[...document.querySelectorAll('main ul[aria-label="Your domains"] li')].find((li) => li.innerText.includes("${stamp}.example.org"))`;
check("a custom domain waits for its DNS record", await until(`${row}?.innerText.includes("Waiting for DNS") && ${row}.innerText.includes("_twtxter.${stamp}.example.org")`));
await click(`[...(${row})?.querySelectorAll("button") ?? []].find((x) => x.textContent.trim() === "Remove")`);
check("and can be removed", await until(`!${row}`));

// The pod's admin page: its people, and a reset link for one of them,
// whose page names them.
await nav("/admin");
const people = `document.querySelectorAll('main ul[aria-label="People on the pod"] > li')`;
check("the admin page lists the pod's people", await until(`${people}.length >= 3`), `${await evaluate(`${people}.length`)} people`);
const whose = await evaluate(`${people}[1]?.querySelector("a")?.textContent ?? ""`);
// Menus open on a press, not a click event; the list may still be
// settling, so press again if the first one missed.
for (let i = 0; i < 3; i++) {
  await evaluate(`${people}[1]?.querySelector('button[aria-label^="Manage"]')?.focus() ?? false`);
  await b.key("Enter");
  if (await until(`!!document.querySelector('[role=menuitem]')`, 2000)) break;
}
await click(`[...document.querySelectorAll("[role=menuitem]")].find((x) => x.textContent.includes("password reset link"))`);
const resetURL = (await until(`(document.querySelector('[role=dialog] input[aria-label="Reset link"]')?.value ?? "").includes("/reset#token=")`))
  ? await evaluate(`document.querySelector('[role=dialog] input[aria-label="Reset link"]').value`)
  : "";
await b.key("Escape");
if (resetURL) await nav(new URL(resetURL).pathname + new URL(resetURL).hash);
check("an admin's reset link opens a page for that person", !!resetURL && (await until(`document.querySelector("main")?.innerText.includes("For ${whose}.")`)), `${whose} ${resetURL || "no link"} ${await evaluate("location.pathname")}`);
await nav("/");

// Phones: settings have the bar with the menu, as every view but a
// conversation and a feed's page does.
await b.size(390, 844, true);
await nav("/settings");
await until(`document.querySelector("main h1")?.innerText === "Settings"`);
await click(`document.querySelector('main button[aria-label="Menu"]')`);
check("on a phone, settings open the menu", await until(`!!document.querySelector('[role=dialog] nav[aria-label="All views"]')`));
await click(`document.querySelector('[role=dialog] a[href="/bookmarks"]')`);
check("and it leads to another view", await until(`location.pathname === "/bookmarks" && !document.querySelector("[role=dialog]")`), await path());
await b.size(1440, 1000);
await nav("/");

// New twts wait in a pill instead of moving the list.
await b.go("/", dark);
const top = await evaluate(`document.querySelector("main article[data-hash]")?.dataset.hash`);
const pill = await until(`[...document.querySelectorAll("main button")].some((x) => /^\\d+ new twts?$/.test(x.textContent.trim()))`, 75000);
const still = await evaluate(`document.querySelector("main article[data-hash]")?.dataset.hash`);
check("new twts arrive in a pill, and the list stays put", pill && still === top);
if (pill) {
  await click(`[...document.querySelectorAll("main button")].find((x) => /^\\d+ new twts?$/.test(x.textContent.trim()))`);
  const moved = await until(`document.querySelector("main article[data-hash]")?.dataset.hash !== ${JSON.stringify(top)}`);
  check("the pill brings them in at the top", moved);
}

// Public pages: a person's profile and one of their twts, for anyone with
// the link; signing in from one leads into the app.
const shared = await evaluate(`fetch("/api/public/users/${nick}/twts").then((r) => r.json()).then((p) => p.items[0]?.hash ?? "")`);
await evaluate(`fetch("/api/logout", { method: "POST" }).then((r) => r.ok)`);
await b.send("Page.navigate", { url: `${app}/~${nick}` });
check(
  "a person's page opens signed out",
  await until(`document.querySelector("main h1")?.innerText === ${JSON.stringify(nick)} && document.querySelectorAll("main article").length >= 1 && !document.querySelector('nav a[href="/mentions"]')`),
);
await b.send("Page.navigate", { url: `${app}/~${nick}/${shared}` });
check("and so does one of their twts", await until(`document.querySelectorAll("main article").length === 1 && document.querySelector("main")?.innerText.includes("#${shared}")`), shared);
if (real) {
  // What a chat app reads when the link is pasted, without running the page.
  const html = await (await fetch(`${app}/~${nick}/${shared}`)).text();
  const og = Object.fromEntries([...html.matchAll(/<meta property="(og:[a-z:]+)" content="([^"]*)">/g)].map((m) => [m[1], m[2]]));
  check("its page carries OpenGraph tags", og["og:type"] === "article" && og["og:url"]?.endsWith(`/~${nick}/${shared}`) && !!og["og:image"] && !!og["og:description"], JSON.stringify(og).slice(0, 160));
}
await click(`[...document.querySelectorAll("header a")].find((a) => a.innerText.trim() === "Sign in")`);
await until(`location.pathname === "/login" && !!document.querySelector('input[autocomplete~="username"]')`);
check("signing in from it opens the twt in the app", await signIn(`/^\\/t\\/${shared}$/`));

// msw updates its worker without catching the promise, which rejects when
// Chrome swaps the registration: the mock's plumbing, not the app.
const errors = b.errors.filter((e) => !e.includes("mockServiceWorker.js"));
check("no errors in the console", errors.length === 0, errors.slice(0, 3).join(" | "));
check("nothing broke the Content-Security-Policy", b.violations.length === 0, b.violations.slice(0, 2).join(" | "));
await b.shot("end");
b.close();
const failed = results.filter((r) => !r.ok);
console.log(`\n${results.length - failed.length}/${results.length} passed against ${app}`);
process.exit(failed.length ? 1 : 0);
