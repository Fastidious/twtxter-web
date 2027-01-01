import { cn } from "@/lib/cn";

/**
 * A view's count beside its name, in a circle that grows into a pill:
 * filled with the mentions' color for a loud view, quietly for the others.
 * The digits are the text's font, each as wide as it is, and centred.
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
        "flex h-5 min-w-5 shrink-0 items-center justify-center rounded-full px-1.5 text-meta",
        loud ? "bg-mention font-semibold text-on-accent" : "bg-surface-2 font-medium text-muted",
        className,
      )}
    >
      <span className="[text-box:trim-both_cap_alphabetic]">{n > 999 ? "999+" : n}</span>
    </span>
  );
}
