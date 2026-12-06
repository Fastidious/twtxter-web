import { ImageOff } from "lucide-react";
import { type ComponentProps, type ReactNode, useCallback, useMemo, useSyncExternalStore } from "react";
import { cn } from "@/lib/cn";

/**
 * When each image that failed to load failed, by its src. A list that
 * remounts its rows as they scroll by draws the placeholder straight away
 * instead of asking again; a failure older than RETRY_MS is tried once
 * more by the next image to mount, since the pod forgets most failures
 * within minutes.
 */
const failedAt = new Map<string, number>();
const listeners = new Set<() => void>();
const RETRY_MS = 5 * 60_000;

function subscribe(l: () => void) {
  listeners.add(l);
  return () => {
    listeners.delete(l);
  };
}

/**
 * Whether the image at src failed to load, and the call that says it did
 * (an <img>'s onError). Every image showing the same src learns of it, so
 * a gallery's tile and its viewer agree.
 */
export function useBroken(src: string | undefined): [broken: boolean, fail: () => void] {
  // A failure from before this image mounted counts while it's fresh;
  // one after, always.
  // biome-ignore lint/correctness/useExhaustiveDependencies: a new src starts its own clock
  const since = useMemo(() => Date.now(), [src]);
  const broken = useSyncExternalStore(subscribe, () => {
    const at = src ? failedAt.get(src) : undefined;
    return at !== undefined && since - at < RETRY_MS;
  });
  const fail = useCallback(() => {
    if (!src) return;
    failedAt.set(src, Date.now());
    for (const l of listeners) l();
  }, [src]);
  return [broken, fail];
}

/** An <img> that, once its image fails to load, draws fallback in its place. */
export function Picture({ fallback, onError, ...props }: ComponentProps<"img"> & { fallback: ReactNode }) {
  const [broken, fail] = useBroken(props.src);
  if (broken) return fallback;
  return (
    // biome-ignore lint/a11y/useAltText: alt comes in props
    <img
      {...props}
      onError={(e) => {
        fail();
        onError?.(e);
      }}
    />
  );
}

/**
 * What stands where an image couldn't be shown, filling the box the image
 * had, so nothing around it moves. It names the image by its alt; a
 * decorative one stays silent. Small, it's the icon alone; the words show
 * once the box is wide enough for them.
 */
export function Unavailable({
  alt,
  decorative,
  small,
  className,
}: {
  alt?: string;
  decorative?: boolean;
  small?: boolean;
  className?: string;
}) {
  const look = cn("hatched @container flex flex-col items-center justify-center gap-2 bg-surface-2 text-faint", className);
  const inside = (
    <>
      <ImageOff aria-hidden size={small ? 18 : 22} strokeWidth={1.5} />
      {!small && (
        <span aria-hidden className="hidden px-2 text-center font-mono text-meta @min-[9rem]:block">
          image unavailable
        </span>
      )}
    </>
  );
  if (decorative) {
    return (
      <span aria-hidden className={look}>
        {inside}
      </span>
    );
  }
  return (
    <span role="img" aria-label={alt ? `${alt} (image unavailable)` : "Image unavailable"} className={look}>
      {inside}
    </span>
  );
}
