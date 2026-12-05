// Color math for checking WCAG contrast: sRGB hex, OKLCH, relative
// luminance. Used by the theme contrast tests.

type RGB = [number, number, number];

export function hex(h: string): RGB {
  const v = h.replace("#", "");
  return [0, 2, 4].map((i) => Number.parseInt(v.slice(i, i + 2), 16) / 255) as RGB;
}

export function toHex([r, g, b]: RGB): string {
  return `#${[r, g, b]
    .map((c) =>
      Math.round(Math.min(1, Math.max(0, c)) * 255)
        .toString(16)
        .padStart(2, "0"),
    )
    .join("")}`;
}

const lin = (c: number) => (c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4);
const gam = (c: number) => (c <= 0.0031308 ? 12.92 * c : 1.055 * c ** (1 / 2.4) - 0.055);

export function luminance(c: RGB): number {
  const [r, g, b] = c.map(lin) as RGB;
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

export function ratio(a: RGB, b: RGB): number {
  const [x, y] = [luminance(a), luminance(b)].sort((m, n) => n - m) as [number, number];
  return (x + 0.05) / (y + 0.05);
}

export function toOklch(c: RGB): [number, number, number] {
  const [r, g, b] = c.map(lin) as RGB;
  const l = Math.cbrt(0.4122214708 * r + 0.5363325363 * g + 0.0514459929 * b);
  const m = Math.cbrt(0.2119034982 * r + 0.6806995451 * g + 0.1073969566 * b);
  const s = Math.cbrt(0.0883024619 * r + 0.2817188376 * g + 0.6299787005 * b);
  const L = 0.2104542553 * l + 0.793617785 * m - 0.0040720468 * s;
  const A = 1.9779984951 * l - 2.428592205 * m + 0.4505937099 * s;
  const B = 0.0259040371 * l + 0.7827717662 * m - 0.808675766 * s;
  return [L, Math.hypot(A, B), ((Math.atan2(B, A) * 180) / Math.PI + 360) % 360];
}

function oklchRaw(L: number, C: number, H: number): RGB {
  const A = C * Math.cos((H * Math.PI) / 180);
  const B = C * Math.sin((H * Math.PI) / 180);
  const l = (L + 0.3963377774 * A + 0.2158037573 * B) ** 3;
  const m = (L - 0.1055613458 * A - 0.0638541728 * B) ** 3;
  const s = (L - 0.0894841775 * A - 1.291485548 * B) ** 3;
  return [
    gam(4.0767416621 * l - 3.3077115913 * m + 0.2309699292 * s),
    gam(-1.2684380046 * l + 2.6097574011 * m - 0.3413193965 * s),
    gam(-0.0041960863 * l - 0.7034186147 * m + 1.707614701 * s),
  ];
}

/**
 * OKLCH to sRGB as browsers render it today: out-of-gamut channels are
 * clipped (CSS Color 4's chroma-reducing gamut mapping isn't what ships).
 */
export function oklch(L: number, C: number, H: number): RGB {
  return oklchRaw(L, C, H).map((v) => Math.min(1, Math.max(0, v))) as RGB;
}

/**
 * The closest color to fg, by OKLCH lightness alone, that reaches min
 * against every background: for proposing a fix.
 */
export function nearestPassing(fg: string, bgs: string[], min: number): string | undefined {
  const [L, C, H] = toOklch(hex(fg));
  const ok = (c: RGB) => bgs.every((b) => ratio(c, hex(b)) >= min);
  for (let d = 0; d <= 1; d += 0.0025) {
    for (const l of [L + d, L - d]) {
      if (l < 0 || l > 1) continue;
      const c = oklch(l, C, H);
      if (ok(c)) return toHex(c);
    }
  }
  return undefined;
}
