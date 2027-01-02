import { BadgeCheck, Link2 } from "lucide-react";
import type { Link } from "@/api/types.gen";
import { cn } from "@/lib/cn";

/** The seal of a link whose page links back to the profile with rel="me". */
export function VerifiedSeal({ className }: { className?: string }) {
  return (
    <BadgeCheck
      role="img"
      aria-label="Verified"
      aria-hidden={false}
      className={cn("size-3.5 shrink-0 text-success", className)}
      strokeWidth={2}
    />
  );
}

// The widest an edge of the row fades, in pixels.
const fade = 24;

/** Fades each edge of the row by what's hidden past it, up to the widest. */
function fadeEdges(ul: HTMLUListElement) {
  const place = () => {
    const before = Math.max(0, ul.scrollLeft);
    const after = Math.max(0, ul.scrollWidth - ul.clientWidth - before);
    ul.style.setProperty("--fade-start", `${Math.min(fade, before)}px`);
    ul.style.setProperty("--fade-end", `${Math.min(fade, after)}px`);
  };
  // The links too: their widths change when the font comes in.
  const sizes = new ResizeObserver(place);
  for (const el of [ul, ...ul.children]) sizes.observe(el);
  ul.addEventListener("scroll", place, { passive: true });
  place();
  return () => {
    sizes.disconnect();
    ul.removeEventListener("scroll", place);
  };
}

/**
 * A profile's links: on phones one row that scrolls sideways, to the
 * screen's edges; wrapped where there's room. me: they're of someone here,
 * whose pages they are.
 */
export function ProfileLinks({ links, me }: { links?: Link[]; me?: boolean }) {
  if (!links?.length) return null;
  return (
    <ul
      // Another profile's links start from the first one again.
      key={links.map((l) => l.url).join(" ")}
      ref={fadeEdges}
      // The row's padding is room for the links' touch areas and focus
      // outlines, which it would cut off; the margins take it back.
      className="mt-3 flex gap-x-4 gap-y-1.5 max-md:scroll-row max-md:-mx-(--gutter) max-md:mt-0 max-md:-mb-3 max-md:px-(--gutter) max-md:py-3 md:flex-wrap md:gap-x-5"
    >
      {links.map((l) => (
        <li key={l.url} className="flex min-w-0 items-center gap-1.5 max-md:shrink-0">
          <a
            href={l.url}
            target="_blank"
            rel={`${me ? "me " : ""}noopener noreferrer nofollow ugc`}
            className="flex min-w-0 items-center gap-1.5 text-small text-link underline-offset-4 hover:underline max-md:tap"
          >
            <Link2 className="size-3.5 shrink-0" strokeWidth={2} />
            <span className="min-w-0 max-md:max-w-60 max-md:truncate md:wrap-anywhere">{l.title || l.url.replace(/^https?:\/\//, "")}</span>
          </a>
          {l.verified && <VerifiedSeal />}
        </li>
      ))}
    </ul>
  );
}
