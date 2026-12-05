import { useMutation, useQueryClient } from "@tanstack/react-query";
import { TriangleAlert } from "lucide-react";
import { toast } from "sonner";
import { formErrors } from "@/api/account";
import { decideCert } from "@/api/reading";
import type { CertReview as CertReviewT } from "@/api/types.gen";
import { cn } from "@/lib/cn";
import { Button } from "../ui/primitives";

const day = (ms: number) => new Date(ms).toLocaleDateString(undefined, { day: "numeric", month: "short", year: "numeric" });

/**
 * An admin's review of a Gemini server's new certificate, as twtxter asks
 * it: across a feed's page, or framed in the admin page's list.
 */
export function CertReview({ review: r, framed }: { review: CertReviewT; framed?: boolean }) {
  const qc = useQueryClient();
  const decide = useMutation({
    mutationFn: (trust: boolean) => decideCert(r.server, trust, { fingerprint: r.presented }),
    onSuccess: (_d, trust) => {
      toast(trust ? `Trusted ${r.name}'s new certificate. Its feeds are read again.` : `Kept ${r.name}'s old certificate`);
      for (const key of ["feed", "following", "admin", "counts"]) void qc.invalidateQueries({ queryKey: [key] });
    },
    onError: (e) => toast.error(formErrors(e).message ?? "Couldn't decide. Try again."),
  });
  return (
    <section
      aria-label="Certificate review"
      className={cn(
        "bg-[color-mix(in_oklab,var(--tx-warn)_8%,transparent)] text-small text-fg",
        framed
          ? "rounded-[10px] border border-[color-mix(in_oklab,var(--tx-warn)_35%,transparent)] p-4"
          : "border-b border-line px-(--gutter) py-4",
      )}
    >
      <h2 className="flex items-center gap-2 font-semibold">
        <TriangleAlert className="size-4 shrink-0 text-warn" strokeWidth={2} />
        {r.name} presents a different certificate
      </h2>
      <p className="mt-1.5 max-w-[64ch] text-muted">
        That's expected if its owner replaced the certificate early, and it's also what someone intercepting the connection would look like.
        If you can, compare the new fingerprint with one its owner publishes. Its feeds aren't read until you trust it, for everyone on the
        pod.
      </p>
      {r.feeds && r.feeds.length > 0 && (
        <p className="mt-2 text-muted">
          Waiting: <span className="font-mono text-meta text-fg [overflow-wrap:anywhere]">{r.feeds.join(", ")}</span>
        </p>
      )}
      <dl className="mt-3 grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-2">
        <dt className="text-muted">Trusted</dt>
        <dd>
          <code className="block break-all font-mono text-meta text-fg">{r.trusted}</code>
          <span className="text-meta text-faint">
            {r.trustedAt ? `Since ${day(r.trustedAt)}, valid` : "Valid"} until {day(r.trustedUntil)}
          </span>
        </dd>
        <dt className="text-muted">New</dt>
        <dd>
          <code className="block break-all font-mono text-meta text-fg">{r.presented}</code>
          <span className="text-meta text-faint">Valid until {day(r.presentedUntil)}</span>
        </dd>
      </dl>
      <div className="mt-3 flex flex-wrap gap-2">
        <Button size="sm" variant="primary" onClick={() => decide.mutate(true)} disabled={decide.isPending}>
          Trust the new certificate
        </Button>
        <Button size="sm" variant="outline" onClick={() => decide.mutate(false)} disabled={decide.isPending}>
          Keep refusing it
        </Button>
      </div>
    </section>
  );
}
