// Nothing shows around the column's round corners, or above it, as twts
// scroll by under its title bar: the pixels there look the same at every scroll.
//   node scripts/corners.mjs http://127.0.0.1:5179 shots
import { dark, launch, light } from "./cdp.mjs";

const [app = "http://127.0.0.1:5179", out = "./shots"] = process.argv.slice(2);
const b = await launch(app, `${out}/corners`, 9337); // its own port, so it can run beside the others
let bad = 0;

async function around() {
  const { x, width, top } = await b.evaluate(`(({ x, width }) => ({ x, width, top: scrollY }))(document.querySelector("main").getBoundingClientRect())`);
  const [left, right] = [Math.floor(x) - 2, Math.ceil(x + width) + 2];
  const parts = [
    { x: left, y: 0, width: right - left, height: 11 },
    { x: left, y: 0, width: 8, height: 15 },
    { x: right - 8, y: 0, width: 8, height: 15 },
  ];
  // A clip is measured from the page's top, not the window's.
  const shots = [];
  for (const clip of parts) shots.push((await b.send("Page.captureScreenshot", { format: "png", clip: { ...clip, y: top, scale: 1 } })).data);
  return shots;
}

// The most any color of a pixel differs by, of 255: 1 or 2 is how the
// corner's edge is rounded, which nobody sees.
const apart = (one, two) =>
  b.evaluate(`(async () => {
    const pixels = async (png) => {
      const i = new Image();
      i.src = "data:image/png;base64," + png;
      await i.decode();
      const g = Object.assign(document.createElement("canvas"), { width: i.width, height: i.height }).getContext("2d");
      g.drawImage(i, 0, 0);
      return g.getImageData(0, 0, i.width, i.height).data;
    };
    let most = 0;
    for (const [p, q] of ${JSON.stringify(one.map((png, i) => [png, two[i]]))}) {
      const [x, y] = [await pixels(p), await pixels(q)];
      x.forEach((v, i) => { most = Math.max(most, Math.abs(v - y[i])); });
    }
    return most;
  })()`);

// At an odd width the column starts at a part of a pixel.
for (const [width, look, path] of [
  [1440, dark, "/"],
  [1281, light, "/"],
  [1025, dark, "/"],
  [1281, dark, "/t/y5jmkzfyn23a"],
]) {
  await b.size(width, 700);
  await b.go(path, look);
  // Rows are mostly see-through: striped, whatever shows of them is seen.
  await b.evaluate(`document.head.append(Object.assign(document.createElement("style"), {
    textContent: "main article { background: repeating-linear-gradient(red 0 7px, lime 7px 13px) !important }" })); true`);
  let first;
  const differs = [];
  for (const y of [0, 150, 290, 431]) {
    const at = await b.evaluate(`new Promise((r) => { scrollTo(0, ${y}); requestAnimationFrame(() => requestAnimationFrame(() => r(scrollY))); })`);
    if (at !== y) throw new Error(`${path} at ${width}: scrolled to ${at}, not ${y}`);
    const now = await around();
    first ??= now;
    const off = await apart(first, now);
    if (off > 3) differs.push(`${off} at ${y}`);
  }
  if (differs.length) bad++;
  console.log(`${differs.length ? "FAIL" : "ok  "} ${path} at ${width}, ${look.mode}${differs.length ? `: off by ${differs.join(", ")}` : ""}`);
}
b.close();
process.exit(bad ? 1 : 0);
