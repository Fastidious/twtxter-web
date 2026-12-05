import { useState } from "react";
import { useFollow } from "@/api/actions";
import { ApiError } from "@/api/client";
import { useOpenFeedURL } from "@/api/reading";
import { cn } from "@/lib/cn";
import { Button, Spinner } from "../ui/primitives";

/**
 * Following a feed by its address, or opening it to read it first: on
 * Discover, and in the dialog Following opens. onDone runs once either
 * worked.
 */
export function FollowByAddress({ onDone, autoFocus, className }: { onDone?: () => void; autoFocus?: boolean; className?: string }) {
  const { follow } = useFollow({ inline: true });
  const openURL = useOpenFeedURL({ inline: true });
  const [url, setUrl] = useState("");
  const [error, setError] = useState<string>();
  const failed = (err: unknown) => setError(err instanceof ApiError ? err.message : undefined);
  return (
    // The field takes a row of its own where a URL wouldn't have room beside the buttons.
    <div className={cn("@container", className)}>
      <form
        className="flex flex-wrap gap-2"
        onSubmit={(e) => {
          e.preventDefault();
          setError(undefined);
          follow.mutate(
            { url: url.trim(), nick: "" },
            {
              onSuccess: () => {
                setUrl("");
                onDone?.();
              },
              onError: failed,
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
          autoFocus={autoFocus}
          aria-invalid={!!error}
          className="h-10 w-full min-w-0 rounded-[8px] border border-line-strong bg-surface px-3 font-mono text-small text-fg outline-none placeholder:text-faint focus:border-accent/70 aria-invalid:border-error pointer-coarse:text-read @sm:w-auto @sm:flex-1"
        />
        <Button
          variant="outline"
          className="flex-1 @sm:flex-none"
          disabled={!url.trim() || openURL.isPending}
          onClick={() => {
            setError(undefined);
            openURL.mutate({ url: url.trim() }, { onSuccess: () => onDone?.(), onError: failed });
          }}
        >
          {openURL.isPending && <Spinner />}
          Open
        </Button>
        <Button variant="primary" type="submit" className="flex-1 @sm:flex-none" disabled={!url.trim() || follow.isPending}>
          Follow
        </Button>
      </form>
      {error && <p className="mt-2 text-small text-error">{error}</p>}
    </div>
  );
}
