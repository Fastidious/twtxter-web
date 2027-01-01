import { useLayoutEffect, useRef } from "react";
import { cn } from "@/lib/cn";

type Spot = { x: number; w: number };

const SLIDE = 420; // ms
/** The most a slide moves on by in one frame, in ms. */
const FRAME = 34;
/** How long a slide may wait for the page to draw without a hitch, in ms. */
const WAIT = 400;

/** Where a track's pill was when its page went, for the page that takes its place. */
const left = new Map<string, Spot & { at: number }>();

/**
 * The pill behind the chosen one of a row of choices. It slides there when
 * the choice changes, and is simply there when the row first shows or its
 * labels change. It goes in the row's track, which is positioned, beside
 * the choices; the chosen one has data-on.
 *
 * Some choices open another page with the same row on it, such as Latest
 * and Conversations. Named by keep, the pill goes on from where it was on
 * the page before.
 *
 * Not a CSS transition: picking often renders a whole page of twts in the
 * same moment, and a transition skips what it couldn't draw meanwhile, so
 * the pill would jump. Here it sets off once frames come on time again,
 * and a late one only holds it up.
 */
export function Slider({ at, keep, className }: { at: string; keep?: string; className?: string }) {
  const ref = useRef<HTMLSpanElement>(null);
  const spot = useRef<Spot>(null);
  const frame = useRef(0);

  const place = useRef((slide: boolean) => {
    const pill = ref.current;
    const track = pill?.parentElement;
    const on = track?.querySelector<HTMLElement>("[data-on]");
    if (!pill || !track || !on?.offsetWidth) return; // hidden: placed once it shows
    const to = drawn(on, track);
    const was = spot.current;
    if (was && Math.abs(was.x - to.x) < 0.1 && Math.abs(was.w - to.w) < 0.1) return;
    spot.current = to;
    cancelAnimationFrame(frame.current);
    if (!slide || !was || matchMedia("(prefers-reduced-motion: reduce)").matches) return put(pill, to);
    const from = drawn(pill, track);
    let done = 0;
    let first: number | undefined;
    let last = 0;
    let onTime = 0;
    const step = (now: number) => {
      first ??= now;
      const took = now - (last || now);
      last = now;
      onTime = took > 0 && took < FRAME ? onTime + 1 : 0;
      if (!done && onTime < 2 && now - first < WAIT) {
        frame.current = requestAnimationFrame(step);
        return;
      }
      done = Math.min(1, done + Math.min(took, FRAME) / SLIDE);
      const eased = (1 - Math.cos(Math.PI * done)) / 2;
      put(pill, { x: from.x + (to.x - from.x) * eased, w: from.w + (to.w - from.w) * eased });
      if (done < 1) frame.current = requestAnimationFrame(step);
    };
    frame.current = requestAnimationFrame(step);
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
      cancelAnimationFrame(frame.current);
      if (keep && spot.current) left.set(keep, { ...drawn(pill, track), at: performance.now() });
      spot.current = null; // React may run this again on the same pill
    };
  }, [keep]);

  return (
    <span
      ref={ref}
      aria-hidden
      className={cn(
        "pointer-events-none absolute top-0.5 bottom-0.5 left-0 w-0 rounded-full bg-surface-2 shadow-[0_0_0_1px_var(--tx-border-strong)]",
        className,
      )}
    />
  );
}

/** Where an element of the track is now: for the pill, maybe halfway. */
function drawn(el: HTMLElement, track: HTMLElement): Spot {
  const box = el.getBoundingClientRect();
  return { x: box.left - track.getBoundingClientRect().left - track.clientLeft, w: box.width };
}

function put(pill: HTMLElement, { x, w }: Spot) {
  pill.style.transform = `translateX(${x}px)`;
  pill.style.width = `${w}px`;
}
