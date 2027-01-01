import { useQuery } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { Search } from "lucide-react";
import { useState } from "react";
import { useFollow } from "@/api/actions";
import { discoverQuery, sessionQuery } from "@/api/queries";
import { useReader, useSignInNext } from "@/lib/reader";
import { Author } from "../twt/Author";
import { Avatar } from "../twt/Avatar";
import { Button, Kbd } from "../ui/primitives";

/** The right column when no conversation is open: search, and a few feeds worth a look. */
export function Discovery() {
  return useReader() ? <AboutPod /> : <Suggestions />;
}

/** A reader's right column: what they're reading, and where to sign in. */
function AboutPod() {
  const pod = useQuery(sessionQuery()).data?.pod;
  const next = useSignInNext();
  return (
    <div className="flex flex-col gap-7 pt-(--above) pb-[11px]">
      <section className="rounded-pop border border-line bg-sheet px-5 py-5">
        <h2 className="text-[17px] font-semibold text-fg">You're reading {pod?.name ?? "a twtxter pod"}</h2>
        <p className="mt-2 text-small leading-relaxed text-muted">
          An invite-only{" "}
          <a href="https://twtxt.dev" target="_blank" rel="noopener noreferrer" className="text-link underline-offset-4 hover:underline">
            twtxt
          </a>{" "}
          pod. The timeline is the people here and whoever they talk with; a conversation shows every reply the pod has seen.
        </p>
        <Link to="/login" search={{ next }} className="mt-4 block">
          <Button variant="primary" className="w-full" tabIndex={-1}>
            Sign in
          </Button>
        </Link>
        <p className="mt-3 text-small text-faint">No account? Ask someone here for an invite.</p>
      </section>
      <footer className="mt-auto flex flex-col gap-2 text-small text-faint">
        {pod && <PodVersion name={pod.name} version={pod.version} />}
      </footer>
    </div>
  );
}

function Suggestions() {
  const navigate = useNavigate();
  const [q, setQ] = useState("");
  const session = useQuery(sessionQuery()).data;
  const suggestions = useQuery(discoverQuery()).data ?? [];
  const { follow } = useFollow();
  return (
    <div className="flex flex-col gap-7 pt-(--above) pb-[11px]">
      {/* As tall as the column's title bar, so the two line up. */}
      <form
        onSubmit={(e) => {
          e.preventDefault();
          navigate({ to: "/search", search: { q } });
        }}
        className="relative"
      >
        <Search className="pointer-events-none absolute top-1/2 left-4.5 size-4 -translate-y-1/2 text-faint" strokeWidth={2} />
        <input
          value={q}
          onChange={(e) => setQ(e.target.value)}
          placeholder="Search twts"
          aria-label="Search twts"
          className="h-[57px] w-full rounded-full border border-line bg-sheet pr-12 pl-11 text-fg outline-none transition-colors pointer-coarse:text-read placeholder:text-faint focus:border-accent/70"
        />
        <Kbd className="keyhint absolute top-1/2 right-4.5 -translate-y-1/2">/</Kbd>
      </form>

      {suggestions.length > 0 && (
        <section>
          <h2 className="mb-1 text-[17px] font-semibold text-fg">Followed by people you follow</h2>
          <p className="mb-3 text-small text-faint">Feeds that turn up in your follows' lists.</p>
          <ul className="flex flex-col">
            {suggestions.slice(0, 4).map((s) => (
              <li key={s.feed.url} className="flex items-center gap-2.5 py-2.5">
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
          <Kbd>?</Kbd> shortcuts · <Kbd>⌘K</Kbd> commands
        </p>
        {session && <PodVersion name={session.pod.name} version={session.pod.version} />}
      </footer>
    </div>
  );
}

/** The footer line naming the pod and the twtxterd it runs, linked to the source. */
function PodVersion({ name, version }: { name: string; version: string }) {
  return (
    <p className="font-mono text-meta">
      {name} runs{" "}
      <a
        href="https://git.mills.io/fastidious/twtxter-web"
        target="_blank"
        rel="noopener noreferrer"
        className="underline underline-offset-4 transition-colors hover:text-fg"
      >
        twtxterd
      </a>{" "}
      {version}
    </p>
  );
}
