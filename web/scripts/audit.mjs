// Responsive audit of the mock prototype: every route at every width, in
// headless Chrome. Reports horizontal overflow (the page scrolls sideways,
// or an element pokes out of the viewport), controls too small to tap, and
// text fields iOS would zoom into.
//   npm run dev:mock -- --port 5179   (in another terminal)
//   node scripts/audit.mjs http://127.0.0.1:5179 shots [width...]
import { dark, launch } from "./cdp.mjs";

const [app = "http://127.0.0.1:5179", out = "./shots", ...only] = process.argv.slice(2);
const widths = only.length ? only.map(Number) : [320, 360, 390, 430, 600, 767, 768, 834, 1024, 1180, 1279, 1280, 1366, 1439, 1440, 1920];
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
  "/t/y5jmkzfyn23a",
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
// Overlays, opened from the timeline with a key.
const overlays = [
  ["composer", "n", 0],
  ["palette", "k", 4],
  ["help", "?", 8],
];

const probe = `(() => {
  const vw = document.documentElement.clientWidth;
  const out = [];
  const name = (el) => {
    const label = el.getAttribute("aria-label") || el.textContent.trim().replace(/\\s+/g, " ").slice(0, 40);
    return el.tagName.toLowerCase() + (label ? ' "' + label + '"' : "") + " ." + String(el.className).split(/\\s+/).slice(0, 4).join(".");
  };
  const clipped = (el) => {
    for (let p = el.parentElement; p; p = p.parentElement) {
      const s = getComputedStyle(p);
      if (s.overflowX !== "visible" || s.display === "none") return true;
    }
    return false;
  };
  for (const el of document.querySelectorAll("body *")) {
    const r = el.getBoundingClientRect();
    if (!r.width || !r.height) continue;
    if ((r.right > vw + 1 || r.left < -1) && !clipped(el) && getComputedStyle(el).position !== "fixed") out.push("pokes out: " + name(el) + " [" + Math.round(r.left) + "," + Math.round(r.right) + "]");
  }
  const sw = document.documentElement.scrollWidth;
  if (sw > vw + 1) out.unshift("page scrolls sideways: " + sw + " > " + vw);
  const small = [];
  if (vw < 768) {
    for (const el of document.querySelectorAll("button, a[href], [role=tab], [role=radio], input[type=checkbox], [role=switch]")) {
      const r = el.getBoundingClientRect();
      if (!r.width || !r.height || el.closest("[aria-hidden=true], .twt-text, .sr-only")) continue;
      // A link within a sentence is as tall as its line.
      if (getComputedStyle(el).display === "inline" && [...el.parentElement.childNodes].some((n) => n.nodeType === 3 && n.data.trim())) continue;
      // The tap utility widens the hit area with an ::after.
      const a = getComputedStyle(el, "::after");
      const grow = (v) => (a.position === "absolute" ? Math.max(0, -parseFloat(v) || 0) : 0);
      const w = r.width + grow(a.left) + grow(a.right);
      const h = r.height + grow(a.top) + grow(a.bottom);
      if (Math.round(w) < 32 || Math.round(h) < 32) small.push(name(el) + " " + Math.round(w) + "x" + Math.round(h));
    }
  }
  // On a touch screen, iOS zooms the page in on a field whose text is under
  // 16px when it's tapped, and leaves it zoomed.
  const zoom = [];
  if (matchMedia("(pointer: coarse)").matches) {
    for (const el of document.querySelectorAll("input, textarea, select")) {
      if (/^(checkbox|radio|range|file|hidden|button|submit|reset|color|image)$/.test(el.type) || !el.getClientRects().length) continue;
      const px = parseFloat(getComputedStyle(el).fontSize);
      if (px < 16) zoom.push(name(el) + " " + px + "px");
    }
  }
  return { issues: [...new Set(out)].slice(0, 8), small: [...new Set(small)], zoom, coarse: matchMedia("(pointer: coarse)").matches };
})()`;

const b = await launch(app, out, 9336); // its own port, so it can run beside the others
const found = new Map();
const smallSeen = new Map();
const zoomSeen = new Map();
try {
  for (const w of widths) {
    const mobile = w < 768;
    await b.size(w, mobile ? 760 : 860, mobile);
    for (const r of routes) {
      await b.go(r, dark);
      const { issues, small, zoom, coarse } = await b.evaluate(probe);
      if (mobile && !coarse) found.set(`${w}: touch emulation did not apply`, true);
      for (const i of issues) found.set(`${w} ${r}: ${i}`, true);
      for (const s of small) smallSeen.set(s, [...(smallSeen.get(s) ?? []), `${w} ${r}`]);
      for (const z of zoom) zoomSeen.set(z, [...(zoomSeen.get(z) ?? []), `${w} ${r}`]);
    }
    await b.go("/", dark);
    for (const [label, k, mods] of overlays) {
      await b.key(k, mods);
      await new Promise((res) => setTimeout(res, 400));
      const { issues, zoom } = await b.evaluate(probe);
      for (const i of issues) found.set(`${w} ${label}: ${i}`, true);
      for (const z of zoom) zoomSeen.set(z, [...(zoomSeen.get(z) ?? []), `${w} ${label}`]);
      await b.key("Escape");
    }
    console.log(`${w}px checked`);
  }
} finally {
  b.close();
}
console.log(found.size ? `\nOverflow (${found.size}):\n${[...found.keys()].join("\n")}` : "\nNo overflow at any width.");
if (smallSeen.size) {
  console.log(`\nSmall tap targets under 768px (${smallSeen.size}):`);
  for (const [s, where] of smallSeen) console.log(`  ${s}  (${where.length} pages, e.g. ${where[0]})`);
}
if (zoomSeen.size) {
  console.log(`\nFields iOS zooms into when tapped (${zoomSeen.size}):`);
  for (const [z, where] of zoomSeen) console.log(`  ${z}  (${where.length} pages, e.g. ${where[0]})`);
}
if (b.errors.length) console.log(`\npage errors:\n${[...new Set(b.errors)].slice(0, 10).join("\n")}`);
