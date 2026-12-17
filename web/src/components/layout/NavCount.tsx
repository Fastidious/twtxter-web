import { cn } from "@/lib/cn";

/**
 * A view's count beside its name: a plain number, or for a loud view a
 * filled circle that grows into a pill. Both are the same box, as tall as
 * the circle and padded on each side by half of what one digit leaves of
 * that height, so a count's last digit lands in the same column whether
 * it's filled or not, and however many digits it has (the font is mono).
 *
 * The digits are trimmed to their cap height and centred in the box, so
 * where they sit doesn't hang on how each browser places the font's
 * baseline: Firefox put them up to 1.5 device pixels low.
 */
export function NavCount({ n, loud, className }: { n: number; loud?: boolean; className?: string }) {
  return (
    <span
      aria-hidden
      className={cn(
        "flex h-5 min-w-5 shrink-0 items-center justify-end rounded-full px-[calc((1.25rem_-_1ch)/2)] font-mono text-meta tabular-nums",
        loud ? "bg-mention font-medium text-on-accent" : "text-faint",
        className,
      )}
    >
      <span className="[text-box:trim-both_cap_alphabetic]">{n > 999 ? "999+" : n}</span>
    </span>
  );
}
