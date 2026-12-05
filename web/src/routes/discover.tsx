import { useQuery } from "@tanstack/react-query";
import { createFileRoute } from "@tanstack/react-router";
import { useState } from "react";
import { useFollow } from "@/api/actions";
import { ApiError } from "@/api/client";
import { discoverQuery } from "@/api/queries";
import { useOpenFeedURL } from "@/api/reading";
import { Empty, PageHeader } from "@/components/layout/PageHeader";
import { Author } from "@/components/twt/Author";
import { Avatar } from "@/components/twt/Avatar";
import { TimeAgo } from "@/components/twt/TimeAgo";
import { Button, Spinner } from "@/components/ui/primitives";
import { useOpenTwt } from "@/lib/ui";

export const Route = createFileRoute("/discover")({ component: Discover });

function Discover() {
  const list = useQuery(discoverQuery());
  const { follow } = useFollow();
  const openURL = useOpenFeedURL();
  const [url, setUrl] = useState("");
  const [error, setError] = useState<string>();
  const open = useOpenTwt();
  return (
    <>
      <PageHeader title="Discover" />
      <section className="border-b border-line px-(--gutter) py-5">
        <h2 className="font-semibold text-fg">Follow a feed by its address</h2>
        <p className="mt-0.5 text-small text-muted">Any twtxt.txt over https, Gemini or Gopher. Open it to read it before you follow.</p>
        <form
          className="mt-3 flex gap-2"
          onSubmit={(e) => {
            e.preventDefault();
            setError(undefined);
            follow.mutate(
              { url: url.trim(), nick: "" },
              {
                onSuccess: () => setUrl(""),
                onError: (err) => setError(err instanceof ApiError ? err.message : undefined),
              },
            );
          }}
        >
          <input
            value={url}
            onChange={(e) => setUrl(e.target.value)}
            placeholder="https://example.org/twtxt.txt"
            aria-label="Feed address"
            inputMode="url"
            autoCapitalize="none"
            autoCorrect="off"
            spellCheck={false}
            aria-invalid={!!error}
            className="h-10 min-w-0 flex-1 rounded-[8px] border border-line-strong bg-surface px-3 font-mono text-small text-fg outline-none placeholder:text-faint focus:border-accent/70 aria-invalid:border-error pointer-coarse:text-read"
          />
          <Button
            variant="outline"
            disabled={!url.trim() || openURL.isPending}
            onClick={() =>
              openURL.mutate({ url: url.trim() }, { onError: (err) => setError(err instanceof ApiError ? err.message : undefined) })
            }
          >
            {openURL.isPending && <Spinner />}
            Open
          </Button>
          <Button variant="primary" type="submit" disabled={!url.trim() || follow.isPending}>
            Follow
          </Button>
        </form>
        {error && <p className="mt-2 text-small text-error">{error}</p>}
      </section>

      <h2 className="px-(--gutter) pt-5 pb-1 font-semibold text-fg">Followed by people you follow</h2>
      <p className="px-(--gutter) pb-2 text-small text-muted">Found in the follow lists of feeds you read, most shared first.</p>
      {list.isPending ? (
        <div className="flex justify-center py-12">
          <Spinner />
        </div>
      ) : !list.data?.length ? (
        <div className="px-6 py-14">
          <Empty title="No suggestions yet">
            They come from the # follow lines of feeds you follow. Follow a few feeds and check back.
          </Empty>
        </div>
      ) : (
        <ul className="divide-y divide-line">
          {list.data.map((s) => (
            <li key={s.feed.url} className="flex gap-3.5 px-(--gutter) py-4">
              <Avatar feed={s.feed} size={42} />
              <div className="min-w-0 flex-1">
                <div className="flex items-center gap-3">
                  <Author feed={s.feed} className="flex-1" />
                  <Button size="sm" variant="outline" onClick={() => follow.mutate({ url: s.feed.url, nick: s.feed.nick })}>
                    Follow
                  </Button>
                </div>
                <p className="mt-0.5 text-small text-muted">
                  Followed by{" "}
                  {s.sharedBy
                    .slice(0, 3)
                    .map((f) => f.nick)
                    .join(", ")}
                  {s.count > 3 ? ` and ${s.count - 3} more you follow` : ""}
                </p>
                {s.latest && (
                  <button
                    type="button"
                    onClick={() => s.latest && open(s.latest.hash)}
                    className="mt-2 flex w-full items-baseline gap-3 rounded-[8px] border border-line px-3 py-2 text-left text-small transition-colors hover:border-line-strong hover:bg-surface"
                  >
                    <span className="line-clamp-2 flex-1 text-muted">{s.latest.snippet}</span>
                    <TimeAgo ms={s.latest.createdAt} />
                  </button>
                )}
              </div>
            </li>
          ))}
        </ul>
      )}
    </>
  );
}
