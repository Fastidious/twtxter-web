import { useQueryClient } from "@tanstack/react-query";
import { ArrowDown } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { refreshNow } from "@/api/events";
import { cn } from "@/lib/cn";
import { Spinner } from "../ui/primitives";

// How far the circle comes down, pulled, before letting go refreshes; and
// the furthest it comes.
const ready = 64;
const most = 96;
// A pull starts once the finger has moved this far down, so taps and
// scrolls aren't pulls.
const slop = 10;

// Where a pull is something else: a dialog, a menu, a field.
const elsewhere = '[role="dialog"], [data-radix-popper-content-wrapper], input, textarea, select, [contenteditable="true"]';

/**
 * Touch screens: pulling down at the top of a view refreshes it, the app
 * installed having no reload of its own. The page stays put (its bounce is
 * off, in app.css) and a circle comes down over it.
 */
export function PullToRefresh() {
  const qc = useQueryClient();
  const [pull, setPull] = useState(0);
  const [busy, setBusy] = useState(false);
  const [dragging, setDragging] = useState(false);
  const busyRef = useRef(false);

  useEffect(() => {
    let start: { x: number; y: number } | undefined;
    let pulling = false;
    let dist = 0;

    const refresh = async () => {
      busyRef.current = true;
      setBusy(true);
      setPull(ready);
      const t0 = Date.now();
      // Never spins for good: offline, or a pod that doesn't answer.
      await Promise.race([refreshNow(qc).catch(() => {}), sleep(10_000)]);
      await sleep(Math.max(0, 500 - (Date.now() - t0)));
      busyRef.current = false;
      setBusy(false);
      setPull(0);
    };
    const down = (e: TouchEvent) => {
      start = undefined;
      const t = e.touches[0];
      if (!t || e.touches.length > 1 || busyRef.current || window.scrollY > 0) return;
      if (document.body.hasAttribute("data-scroll-locked")) return; // a dialog is open
      if (e.target instanceof Element && e.target.closest(elsewhere)) return;
      start = { x: t.clientX, y: t.clientY };
    };
    const move = (e: TouchEvent) => {
      const t = e.touches[0];
      if (!start || !t) return;
      const dx = t.clientX - start.x;
      const dy = t.clientY - start.y;
      if (!pulling) {
        if (dy < 0 || window.scrollY > 0 || (Math.abs(dx) > slop && Math.abs(dx) > dy)) {
          start = undefined; // a scroll or a swipe
          return;
        }
        if (dy < slop) return;
        pulling = true;
        setDragging(true);
      }
      dist = Math.max(0, Math.min(most, (dy - slop) * 0.5));
      setPull(dist);
    };
    const up = () => {
      start = undefined;
      if (!pulling) return;
      pulling = false;
      setDragging(false);
      if (dist >= ready && navigator.onLine) void refresh();
      else setPull(0);
      dist = 0;
    };
    window.addEventListener("touchstart", down, { passive: true });
    window.addEventListener("touchmove", move, { passive: true });
    window.addEventListener("touchend", up);
    window.addEventListener("touchcancel", up);
    return () => {
      window.removeEventListener("touchstart", down);
      window.removeEventListener("touchmove", move);
      window.removeEventListener("touchend", up);
      window.removeEventListener("touchcancel", up);
    };
  }, [qc]);

  const armed = pull >= ready;
  return (
    <div aria-hidden className="pointer-events-none fixed inset-x-0 top-[env(safe-area-inset-top)] z-40 flex justify-center">
      <div
        data-pull={busy ? "busy" : armed ? "ready" : pull > 0 ? "pulling" : undefined}
        className={cn(
          "flex size-10 items-center justify-center rounded-full border border-line-strong bg-surface shadow-pop",
          !dragging && "transition-[translate,opacity] duration-200 ease-out",
        )}
        style={{ translate: `0 ${pull - 48}px`, opacity: pull ? Math.min(1, pull / ready) : 0 }}
      >
        {busy ? (
          <Spinner className="size-[18px]" />
        ) : (
          <ArrowDown
            className={cn("size-[18px] transition-[rotate,color] duration-150", armed ? "rotate-180 text-accent" : "text-muted")}
            strokeWidth={2}
          />
        )}
      </div>
    </div>
  );
}

const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms));
