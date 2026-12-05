import { useQuery } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { Search } from "lucide-react";
import { useState } from "react";
import { useFollow } from "@/api/actions";
import { discoverQuery, sessionQuery } from "@/api/queries";
import { Author } from "../twt/Author";
import { Avatar } from "../twt/Avatar";
import { Button, Kbd } from "../ui/primitives";

/** The right column when no conversation is open: search, and a few feeds worth a look. */
export function Discovery() {
  const navigate = useNavigate();
  const [q, setQ] = useState("");
  const session = useQuery(sessionQuery()).data;
  const suggestions = useQuery(discoverQuery()).data ?? [];
  const { follow } = useFollow();
  return (
    <div className="flex flex-col gap-8 py-4">
      <form
        onSubmit={(e) => {
          e.preventDefault();
          navigate({ to: "/search", search: { q } });
        }}
        className="relative"
      >
        <Search className="pointer-events-none absolute top-1/2 left-3.5 size-4 -translate-y-1/2 text-faint" strokeWidth={2} />
        <input
          value={q}
          onChange={(e) => setQ(e.target.value)}
          placeholder="Search twts"
          aria-label="Search twts"
          className="h-11 w-full rounded-[10px] border border-line bg-surface pr-10 pl-10 text-fg outline-none transition-colors pointer-coarse:text-read placeholder:text-faint focus:border-accent/70"
        />
        <Kbd className="keyhint absolute top-1/2 right-3 -translate-y-1/2">/</Kbd>
      </form>

      {suggestions.length > 0 && (
        <section>
          <h2 className="mb-1 text-[17px] font-semibold text-fg">Followed by people you follow</h2>
          <p className="mb-3 text-small text-faint">Feeds that turn up in your follows' lists.</p>
          <ul className="flex flex-col">
            {suggestions.slice(0, 4).map((s) => (
              <li key={s.feed.url} className="flex items-center gap-3 py-2.5">
                <Avatar feed={s.feed} size={36} />
                <div className="min-w-0 flex-1">
                  <Author feed={s.feed} />
                  <p className="truncate text-small text-faint">
                    {s.sharedBy
                      .slice(0, 2)
                      .map((f) => f.nick)
                      .join(", ")}
                    {s.count > 2 ? ` and ${s.count - 2} more` : ""}
                  </p>
                </div>
                <Button size="sm" variant="outline" onClick={() => follow.mutate({ url: s.feed.url, nick: s.feed.nick })}>
                  Follow
                </Button>
              </li>
            ))}
          </ul>
          <Link to="/discover" className="mt-1 inline-block text-small font-medium text-accent underline-offset-4 hover:underline">
            See all suggestions
          </Link>
        </section>
      )}

      <footer className="mt-auto flex flex-col gap-2 text-small text-faint">
        <p className="keyhint">
          Press <Kbd>?</Kbd> for keyboard shortcuts, <Kbd>⌘K</Kbd> for everything else.
        </p>
        {session && (
          <p className="font-mono text-meta">
            {session.pod.name} runs twtxter-web {session.pod.version}
          </p>
        )}
      </footer>
    </div>
  );
}
