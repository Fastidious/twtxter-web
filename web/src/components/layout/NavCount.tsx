import { cn } from "@/lib/cn";

/**
 * A view's count beside its name, in a circle that grows into a pill:
 * filled with the mentions' color for a loud view, quietly for the others.
 * It's padded on each side by half of what one digit leaves of its height,
 * so a count's last digit lands in the same column however many digits it
 * has (the font is mono).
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
        loud ? "bg-mention font-medium text-on-accent" : "bg-surface-2 font-normal text-muted",
        className,
      )}
    >
      <span className="[text-box:trim-both_cap_alphabetic]">{n > 999 ? "999+" : n}</span>
    </span>
  );
}
