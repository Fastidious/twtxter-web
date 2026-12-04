import type { Embed, Twt } from "@/api/types.gen";
import { useOpenTwt } from "@/lib/ui";
import { Author } from "./Author";
import { Avatar } from "./Avatar";
import { RichText } from "./RichText";
import { TimeAgo } from "./TimeAgo";

/** Cards under a twt: link previews and quoted twts. */
export function Embeds({ embeds }: { embeds?: Embed[] }) {
  if (!embeds?.length) return null;
  return (
    <div className="mt-3 flex flex-col gap-2">
      {embeds.map((e) =>
        e.kind === "twt" && e.twt ? (
          <QuotedTwt key={e.twt.hash} twt={e.twt} />
        ) : e.link ? (
          <a
            key={e.link.url}
            href={e.link.url}
            target="_blank"
            rel="noopener noreferrer nofollow ugc"
            onClick={(ev) => ev.stopPropagation()}
            className="group/card block rounded-[10px] border border-line px-3.5 py-3 transition-colors hover:border-line-strong hover:bg-surface"
          >
            <div className="font-mono text-meta text-faint">{e.link.site}</div>
            <div className="mt-0.5 font-medium text-fg group-hover/card:underline decoration-1 underline-offset-[3px]">{e.link.title}</div>
            {e.link.description && <div className="mt-0.5 line-clamp-2 text-small text-muted">{e.link.description}</div>}
          </a>
        ) : null,
      )}
    </div>
  );
}

function QuotedTwt({ twt }: { twt: Twt }) {
  const open = useOpenTwt();
  return (
    <div
      role="link"
      tabIndex={0}
      onClick={(e) => {
        e.stopPropagation();
        open(twt.hash);
      }}
      onKeyDown={(e) => {
        if (e.key === "Enter") {
          e.stopPropagation();
          open(twt.hash);
        }
      }}
      className="cursor-pointer rounded-[10px] border border-line px-3.5 py-3 transition-colors hover:border-line-strong hover:bg-surface"
    >
      <div className="flex items-center gap-2 text-small">
        <Avatar feed={twt.feed} size={20} />
        <Author feed={twt.feed} card={false} />
        <TimeAgo ms={twt.createdAt} className="ml-auto" />
      </div>
      <RichText blocks={twt.body} className="mt-1.5 line-clamp-6 text-small text-fg/90" />
    </div>
  );
}
