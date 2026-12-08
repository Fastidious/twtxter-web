// A conversation's rails are about 1.5 CSS px wide, but drawn a whole
// number of device pixels wide. At 1.5 CSS px a rail lands between device
// pixels on every screen but a 2x one, and browsers round a box (a straight
// rail) and a border (a bend) differently: on a 1.5x screen rails came out
// 3 device px and their bends 2; at 1x, 1.25x or 3x the bends blurred.

/**
 * The device pixels a rail takes at a device pixel ratio: the nearest to
 * 1.5 CSS px, a tie going to the even count, so 1x draws 2 (one pixel
 * reads faint) and 3x draws 4, as phones did before.
 */
export function railDevicePixels(dpr: number): number {
  const x = 1.5 * dpr;
  const below = Math.floor(x);
  const over = x - below;
  const n = over > 0.5 ? below + 1 : over < 0.5 ? below : below % 2 === 0 ? below : below + 1;
  return Math.max(1, n);
}

/**
 * Sets --rail on the page for this screen, and again whenever the ratio
 * changes: zooming, or moving the window to another screen.
 */
export function trackRailWidth() {
  const dpr = window.devicePixelRatio || 1;
  document.documentElement.style.setProperty("--rail", `${railDevicePixels(dpr) / dpr}px`);
  window.matchMedia(`(resolution: ${dpr}dppx)`).addEventListener("change", trackRailWidth, { once: true });
}
