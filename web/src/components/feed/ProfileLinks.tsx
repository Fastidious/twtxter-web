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

/** A profile's links. me: they're of someone here, whose pages they are. */
export function ProfileLinks({ links, me }: { links?: Link[]; me?: boolean }) {
  if (!links?.length) return null;
  return (
    <ul className="mt-3 flex flex-wrap gap-x-5 gap-y-1.5">
      {links.map((l) => (
        <li key={l.url} className="flex min-w-0 items-center gap-1.5">
          <a
            href={l.url}
            target="_blank"
            rel={`${me ? "me " : ""}noopener noreferrer nofollow ugc`}
            className="flex min-w-0 items-center gap-1.5 text-small text-link underline-offset-4 hover:underline"
          >
            <Link2 className="size-3.5 shrink-0" strokeWidth={2} />
            <span className="min-w-0 wrap-anywhere">{l.title || l.url.replace(/^https?:\/\//, "")}</span>
          </a>
          {l.verified && <VerifiedSeal />}
        </li>
      ))}
    </ul>
  );
}
