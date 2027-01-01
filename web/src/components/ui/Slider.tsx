import { useLayoutEffect, useRef } from "react";

type Spot = { x: number; w: number };

const SLIDE = 350; // ms
/** The width of the pill's round ends. */
const END = 17;

/** Where a track's pill was when its page went, for the page that takes its place. */
const left = new Map<string, Spot & { at: number }>();

/**
 * The pill behind the chosen one of a row of choices. It slides there when
 * the choice changes, and is simply there when the row first shows or its
 * labels change. It goes in the row's track, which is positioned, beside
 * the choices; the chosen one has data-on.
 *
 * Some choices put another page in place, with the same row on it. Named by
 * keep, the pill goes on from where it was on the page before.
 *
 * Picking often draws a whole page of twts in the same moment, which would
 * hold up a pill that changes width. So it's made of three parts, the two
 * ends and what's between, which only ever move and stretch: the browser
 * does that by itself (on the compositor), however busy the page is.
 */
export function Slider({ at, keep, plain }: { at: string; keep?: string; plain?: boolean }) {
  const ref = useRef<HTMLSpanElement>(null);
  const spot = useRef<Spot>(null);

  const place = useRef((slide: boolean) => {
    const pill = ref.current;
    const track = pill?.parentElement;
    const on = track?.querySelector<HTMLElement>("[data-on]");
    if (!pill || !track || !on?.offsetWidth) return; // hidden: placed once it shows
    const box = on.getBoundingClientRect();
    const to = { x: box.left - pill.getBoundingClientRect().left, w: box.width };
    const was = spot.current;
    if (was && Math.abs(was.x - to.x) < 0.1 && Math.abs(was.w - to.w) < 0.1) return;
    const from = was && slide && !matchMedia("(prefers-reduced-motion: reduce)").matches ? drawn(pill) : undefined;
    spot.current = to;
    put(pill, to, from);
  });

  // biome-ignore lint/correctness/useExhaustiveDependencies: it moves when the choice does
  useLayoutEffect(() => {
    const before = keep ? left.get(keep) : undefined;
    if (keep && before && !spot.current && ref.current) {
      left.delete(keep);
      if (performance.now() - before.at < 500) {
        spot.current = before;
        put(ref.current, before);
      }
    }
    place.current(true);
  }, [at]);

  useLayoutEffect(() => {
    const pill = ref.current;
    const track = pill?.parentElement;
    if (!pill || !track) return;
    // The labels' sizes change as the fonts load, or with a count in one.
    const sizes = new ResizeObserver(() => place.current(false));
    sizes.observe(track);
    for (const el of track.children) if (el !== pill) sizes.observe(el);
    return () => {
      sizes.disconnect();
      if (keep && spot.current) left.set(keep, { ...drawn(pill), at: performance.now() });
      spot.current = null; // React may run this again on the same pill
    };
  }, [keep]);

  const part = `absolute inset-y-0 left-0 bg-surface-2 ${plain ? "border-surface-2" : "border-line-strong"}`;
  return (
    <span ref={ref} aria-hidden className="pointer-events-none absolute inset-x-0 inset-y-px">
      <span className={`${part} border-y`} />
      <span className={`${part} rounded-l-full border border-r-0`} style={{ width: END }} />
      <span className={`${part} rounded-r-full border border-l-0`} style={{ width: END }} />
    </span>
  );
}

/** Where the pill is now, maybe halfway: its ends, less their line around it. */
function drawn(pill: HTMLElement): Spot {
  const [, start, end] = pill.children;
  const x = (start?.getBoundingClientRect().left ?? 0) + 1;
  return { x: x - pill.getBoundingClientRect().left, w: (end?.getBoundingClientRect().right ?? 0) - 1 - x };
}

/** Puts the pill there, sliding if it comes from somewhere. */
function put(pill: HTMLElement, to: Spot, from?: Spot) {
  const [middle, start, end] = pill.children as unknown as HTMLElement[];
  if (!middle || !start || !end) return;
  // The middle reaches a pixel under each end, so no gap shows between.
  const between = (s: Spot) => Math.max(1, s.w + 2 - 2 * (END - 1));
  const full = Math.max(between(to), from ? between(from) : 0);
  middle.style.width = `${full}px`;
  middle.style.transformOrigin = "left";
  const moves: [HTMLElement, (s: Spot) => string][] = [
    [middle, (s) => `translateX(${s.x - 1 + END - 1}px) scaleX(${between(s) / full})`],
    [start, (s) => `translateX(${s.x - 1}px)`],
    [end, (s) => `translateX(${s.x + s.w + 1 - END}px)`],
  ];
  for (const [el, where] of moves) {
    for (const a of el.getAnimations()) a.cancel();
    el.style.transform = where(to);
    if (from)
      el.animate([{ transform: where(from) }, { transform: where(to) }], { duration: SLIDE, easing: "cubic-bezier(0.37, 0, 0.63, 1)" });
  }
}
