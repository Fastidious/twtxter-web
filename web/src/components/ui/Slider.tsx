import { useLayoutEffect, useRef } from "react";
import { cn } from "@/lib/cn";

type Spot = { x: number; w: number };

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
 */
export function Slider({ at, keep, className }: { at: string; keep?: string; className?: string }) {
  const ref = useRef<HTMLSpanElement>(null);
  const spot = useRef<Spot>(null);

  const place = useRef((slide: boolean) => {
    const pill = ref.current;
    const track = pill?.parentElement;
    const on = track?.querySelector<HTMLElement>("[data-on]");
    if (!pill || !track || !on?.offsetWidth) return; // hidden: placed once it shows
    const box = on.getBoundingClientRect();
    const to = { x: box.left - track.getBoundingClientRect().left - track.clientLeft, w: box.width };
    const was = spot.current;
    if (was && Math.abs(was.x - to.x) < 0.1 && Math.abs(was.w - to.w) < 0.1) return;
    spot.current = to;
    put(pill, to, slide && !!was);
  });

  // biome-ignore lint/correctness/useExhaustiveDependencies: it moves when the choice does
  useLayoutEffect(() => {
    const before = keep ? left.get(keep) : undefined;
    if (keep && before && !spot.current && ref.current) {
      left.delete(keep);
      if (performance.now() - before.at < 500) {
        spot.current = before;
        put(ref.current, before, false);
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
      if (!keep || !spot.current) return;
      // Where it's drawn now, which may be halfway.
      const box = pill.getBoundingClientRect();
      left.set(keep, { x: box.left - track.getBoundingClientRect().left - track.clientLeft, w: box.width, at: performance.now() });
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

function put(pill: HTMLElement, { x, w }: Spot, slide: boolean) {
  pill.style.transition = slide ? "transform 260ms var(--ease-out-quint), width 260ms var(--ease-out-quint)" : "none";
  pill.style.transform = `translateX(${x}px)`;
  pill.style.width = `${w}px`;
  if (!slide) pill.getBoundingClientRect(); // so that a slide starts here
}
