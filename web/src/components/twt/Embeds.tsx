import type { Embed, Twt } from "@/api/types.gen";
import { useOpenTwt } from "@/lib/ui";
import { writtenBody } from "@/lib/written";
import { Picture, Unavailable } from "../ui/Picture";
import { Author } from "./Author";
import { Avatar } from "./Avatar";
import { RichText } from "./RichText";
import { TimeAgo } from "./TimeAgo";
import { VideoEmbed } from "./VideoEmbed";

/** Cards under a twt: a video, link previews and quoted twts. */
export function Embeds({ embeds }: { embeds?: Embed[] }) {
  if (!embeds?.length) return null;
  return (
    <div className="mt-3 flex flex-col gap-2">
      {embeds.map((e) =>
        e.kind === "video" && e.video ? (
          <VideoEmbed key={`v:${e.video.url}`} video={e.video} />
        ) : e.kind === "twt" && e.twt ? (
          <QuotedTwt key={e.twt.hash} twt={e.twt} />
        ) : e.link ? (
          <a
            key={e.link.url}
            href={e.link.url}
            target="_blank"
            rel="noopener noreferrer nofollow ugc"
            onClick={(ev) => ev.stopPropagation()}
            className="group/card flex gap-3.5 rounded-card border border-line-card bg-clip-padding px-3.5 py-3 transition-colors hover:border-line-card-strong hover:bg-surface-2/40"
          >
            <div className="min-w-0 flex-1">
              <div className="truncate font-mono text-meta text-faint">{e.link.site}</div>
              <div className="mt-0.5 line-clamp-2 font-medium text-fg group-hover/card:underline decoration-1 underline-offset-[3px]">
                {e.link.title}
              </div>
              {e.link.description && <div className="mt-0.5 line-clamp-2 text-small text-muted">{e.link.description}</div>}
            </div>
            {e.link.image && (
              // A fixed square: the card doesn't change size as the image
              // loads, or when it can't.
              <Picture
                src={e.link.image}
                alt=""
                loading="lazy"
                decoding="async"
                className="size-[72px] shrink-0 rounded-item bg-surface-2 object-cover"
                fallback={<Unavailable decorative small className="size-[72px] shrink-0 rounded-item" />}
              />
            )}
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
      className="cursor-pointer rounded-card border border-line-card bg-clip-padding px-3.5 py-3 transition-colors hover:border-line-card-strong hover:bg-surface-2/40"
    >
      <div className="flex items-center gap-2 text-small">
        <Avatar feed={twt.feed} size={20} />
        <Author feed={twt.feed} card={false} />
        <TimeAgo ms={twt.createdAt} className="ml-auto" />
      </div>
      <RichText blocks={writtenBody(twt)} copyCode={false} className="mt-1.5 line-clamp-6 text-small text-fg/90" />
    </div>
  );
}
