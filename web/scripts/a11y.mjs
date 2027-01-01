// Accessibility audit of the mock prototype with axe-core: every theme in
// light and dark, on every route and overlay, against WCAG 2.2 A and AA.
// Contrast failures are grouped by color pair, so a theme token can be fixed
// once rather than element by element.
//   npm run dev:mock -- --port 5179   (in another terminal)
//   node scripts/a11y.mjs http://127.0.0.1:5179 shots [theme[:mode]...]
import { readFileSync } from "node:fs";
import { createRequire } from "node:module";
import { launch, pasteImage, sleep } from "./cdp.mjs";

const [app = "http://127.0.0.1:5179", out = "./shots", ...only] = process.argv.slice(2);
const axe = readFileSync(createRequire(import.meta.url).resolve("axe-core/axe.min.js"), "utf8");

const looks = ["twtxter", "catppuccin", "tokyonight", "gruvbox"]
  .flatMap((theme) => ["dark", "light"].map((mode) => ({ theme, mode })))
  .filter((l) => !only.length || only.some((o) => `${l.theme}:${l.mode}`.startsWith(o)));
const routes = [
  "/",
  "/conversations",
  "/unread",
  "/mentions",
  "/pod",
  "/bookmarks",
  "/discover",
  "/search?q=twtxt",
  "/following",
  "/following?show=followers",
  "/t/44lyqxkzpfbf",
  "/f/4",
  "/f/5",
  "/settings",
  "/admin",
  "/connect?code=WXYZ-2345",
  "/_design",
  // Signed out (the mock's scenarios).
  "/login?scenario=signedout",
  "/~mika?scenario=signedout",
  "/join/demo?scenario=signedout",
  "/setup?scenario=setup#token=demo",
];
const overlays = [
  ["composer", "n", 0],
  ["reply", "r", 0],
  ["palette", "k", 4],
  ["help", "?", 8],
];

const run = `(async () => {
  if (!window.axe) { ${axe}\n }
  // Let entrance animations (the rails drawing in) finish first; looping
  // ones (skeletons, spinners) never do.
  await Promise.all(document.getAnimations().filter((a) => a.effect?.getTiming().iterations !== Infinity).map((a) => a.finished.catch(() => {})));
  const r = await axe.run(document, { runOnly: { type: "tag", values: ["wcag2a", "wcag2aa", "wcag21a", "wcag21aa", "wcag22aa"] }, resultTypes: ["violations"] });
  return r.violations.map((v) => ({
    id: v.id,
    impact: v.impact,
    help: v.help,
    nodes: v.nodes.map((n) => ({
      target: n.target.join(" "),
      html: n.html.slice(0, 120),
      data: n.any.concat(n.all, n.none).map((c) => c.data).find((d) => d && d.fgColor) || null,
      summary: n.failureSummary.split("\\n").slice(1, 2).join(" ").trim(),
    })),
  }));
})()`;

const b = await launch(app, out, 9335); // its own port, so it can run beside the others
// rule -> key -> { count, where:Set, sample }
const found = new Map();
const note = (look, where, v) => {
  for (const n of v.nodes) {
    const d = n.data;
    const key =
      v.id === "color-contrast" && d
        ? `${look}  ${d.fgColor} on ${d.bgColor}  ${d.contrastRatio}:1 (needs ${d.expectedContrastRatio})`
        : `${n.summary || v.help}  ${n.target}`;
    const rule = found.get(v.id) ?? new Map();
    const e = rule.get(key) ?? { count: 0, where: new Set(), sample: n.html };
    e.count++;
    e.where.add(where);
    rule.set(key, e);
    found.set(v.id, rule);
  }
};

try {
  await b.size(1440, 900);
  for (const look of looks) {
    const name = `${look.theme}:${look.mode}`;
    for (const r of routes) {
      await b.go(r, look);
      for (const v of await b.evaluate(run)) note(name, r, v);
    }
    for (const [label, k, mods] of overlays) {
      await b.go(label === "reply" ? "/t/y5jmkzfyn23a" : "/", look);
      await b.key(k, mods);
      await sleep(500);
      for (const v of await b.evaluate(run)) note(name, label, v);
    }
    // The composer with an image attached, uploaded and undescribed.
    await b.go("/", look);
    await b.key("n");
    await sleep(400);
    await b.evaluate(pasteImage());
    await sleep(2000);
    for (const v of await b.evaluate(run)) note(name, "composer+image", v);
    // Phones: the bottom tabs and the docked reply bar.
    await b.size(390, 844, true);
    for (const r of ["/", "/t/y5jmkzfyn23a"]) {
      await b.go(r, look);
      for (const v of await b.evaluate(run)) note(name, `390 ${r}`, v);
    }
    await b.size(1440, 900);
    console.log(`${name} checked`);
  }
} finally {
  b.close();
}

if (!found.size) console.log("\nNo violations.");
for (const [id, rule] of found) {
  console.log(`\n${id} (${[...rule.values()].reduce((s, e) => s + e.count, 0)} elements)`);
  for (const [key, e] of [...rule].sort((a, b) => b[1].count - a[1].count)) {
    console.log(`  ${key}  x${e.count}  [${[...e.where].slice(0, 4).join(", ")}]`);
    console.log(`      ${e.sample}`);
  }
}
