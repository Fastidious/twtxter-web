import { useInfiniteQuery } from "@tanstack/react-query";
import { createFileRoute, useNavigate } from "@tanstack/react-router";
import { Search as SearchIcon } from "lucide-react";
import { useEffect, useState } from "react";
import { searchQuery } from "@/api/queries";
import type { Search } from "@/api/types.gen";
import { Empty, MarkReadButton, PageHeader } from "@/components/layout/PageHeader";
import { SearchTwtList } from "@/components/twt/TwtList";
import { Kbd } from "@/components/ui/primitives";

export const Route = createFileRoute("/search")({
  validateSearch: (s: Record<string, unknown>): { q?: string } => ({ q: typeof s.q === "string" && s.q ? s.q : undefined }),
  component: SearchPage,
});

/** "1,204 twts in 2024 match “coffee”": what the search found, and how it read it. */
function found(total: number, s: Search) {
  const twts = `${total.toLocaleString()} ${total === 1 ? "twt" : "twts"}`;
  const dates = s.dates ? ` ${s.dates}` : "";
  return s.match ? `${twts}${dates} ${total === 1 ? "matches" : "match"} “${s.match}”` : `${twts}${dates}`;
}

/** "Nothing on 7 December 2025 matches “coffee”", "No twts before 1990". */
function nothing(s: Search) {
  const dates = s.dates ? ` ${s.dates}` : "";
  return s.match ? `Nothing${dates} matches “${s.match}”` : `No twts${dates}`;
}

const Example = ({ children }: { children: string }) => <span className="font-mono whitespace-nowrap text-muted">{children}</span>;

function SearchPage() {
  const { q = "" } = Route.useSearch();
  const navigate = useNavigate();
  const [draft, setDraft] = useState(q);
  useEffect(() => setDraft(q), [q]);
  const results = useInfiniteQuery(searchQuery(q));
  const first = results.data?.pages[0];
  const loaded = results.data?.pages.flatMap((p) => p.items) ?? [];
  return (
    <>
      <PageHeader title="Search">
        {/* Only with results: before a search, "all" could mean everything. */}
        {loaded.length > 0 && <MarkReadButton hashes={loaded.filter((t) => !t.state.read).map((t) => t.hash)} />}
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
            placeholder="Words, #tags, from:nick or dates"
            aria-label="Search twts"
            className="h-12 w-full rounded-[10px] border border-line-strong bg-surface pr-4 pl-11 text-lead text-fg outline-none placeholder:text-faint focus:border-accent/70"
          />
        </div>
        <p className="mt-2.5 text-small text-faint">
          Searches every twt this pod has read. <Example>from:lyse</Example> narrows to one feed, and a date to when:{" "}
          <Example>7 Dec 2025</Example>, <Example>Nov 2024</Example>, <Example>since 2024</Example>.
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
      ) : (
        <>
          {first?.total ? <p className="px-(--gutter) pt-3 pb-1 text-small text-faint">{found(first.total, first)}</p> : null}
          <SearchTwtList
            q={q}
            empty={
              <Empty title={first ? nothing(first) : `Nothing matches “${q}”`}>
                Try fewer words, or check the nick after from:.
                {first?.dates && " To find a date as words, put it in quotes."}
              </Empty>
            }
          />
        </>
      )}
    </>
  );
}
