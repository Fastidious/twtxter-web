import { useQuery } from "@tanstack/react-query";
import { createFileRoute, useNavigate } from "@tanstack/react-router";
import { Search as SearchIcon } from "lucide-react";
import { useEffect, useState } from "react";
import { searchQuery } from "@/api/queries";
import { Empty, MarkReadButton, PageHeader } from "@/components/layout/PageHeader";
import { ListSkeleton } from "@/components/twt/TwtList";
import { TwtRow } from "@/components/twt/TwtRow";
import { Kbd } from "@/components/ui/primitives";

export const Route = createFileRoute("/search")({
  validateSearch: (s: Record<string, unknown>): { q?: string } => (typeof s.q === "string" && s.q ? { q: s.q } : {}),
  component: SearchPage,
});

function SearchPage() {
  const { q = "" } = Route.useSearch();
  const navigate = useNavigate();
  const [draft, setDraft] = useState(q);
  useEffect(() => setDraft(q), [q]);
  const results = useQuery(searchQuery(q));
  const found = results.data?.items ?? [];
  return (
    <>
      <PageHeader title="Search">
        {/* Only with results: before a search, "all" could mean everything. */}
        {found.length > 0 && <MarkReadButton hashes={found.filter((t) => !t.state.read).map((t) => t.hash)} />}
      </PageHeader>
      <form
        onSubmit={(e) => {
          e.preventDefault();
          navigate({ to: "/search", search: { q: draft.trim() || undefined } });
        }}
        className="border-b border-line px-(--gutter) py-4"
      >
        <div className="relative">
          <SearchIcon className="pointer-events-none absolute top-1/2 left-3.5 size-[18px] -translate-y-1/2 text-faint" strokeWidth={2} />
          <input
            autoFocus
            value={draft}
            onChange={(e) => setDraft(e.target.value)}
            onKeyDown={(e) => e.key === "Escape" && e.currentTarget.blur()}
            placeholder="Words, #tags, or from:nick"
            aria-label="Search twts"
            className="h-12 w-full rounded-[10px] border border-line-strong bg-surface pr-4 pl-11 text-lead text-fg outline-none placeholder:text-faint focus:border-accent/70"
          />
        </div>
        <p className="mt-2.5 text-small text-faint">
          Searches every twt this pod has read. <span className="font-mono text-muted">from:lyse</span> narrows to one feed.
        </p>
      </form>
      {!q ? (
        <div className="px-6 py-16">
          <Empty title="Search twts">
            Search the text of every twt this pod has seen.
            <span className="keyhint">
              {" "}
              Press <Kbd>/</Kbd> anywhere to come back here.
            </span>
          </Empty>
        </div>
      ) : results.isPending ? (
        <ListSkeleton />
      ) : found.length ? (
        <>
          <p className="px-(--gutter) pt-3 pb-1 text-small text-faint">
            {found.length} {found.length === 1 ? "twt" : "twts"} match “{q}”
          </p>
          <div className="divide-y divide-line">
            {found.map((t) => (
              <TwtRow key={t.hash} twt={t} />
            ))}
          </div>
        </>
      ) : (
        <div className="px-6 py-16">
          <Empty title={`Nothing matches “${q}”`}>Try fewer words, or check the nick after from:.</Empty>
        </div>
      )}
    </>
  );
}
