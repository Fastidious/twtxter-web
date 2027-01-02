import { Play } from "lucide-react";
import { useEffect, useRef, useState, useSyncExternalStore } from "react";
import type { Video } from "@/api/types.gen";
import { cn } from "@/lib/cn";
import { Picture } from "../ui/Picture";

/**
 * The one video playing, by its box's key: starting another sends this
 * one back to its still, which stops it.
 */
let playing = 0;
let keys = 0;
const listeners = new Set<() => void>();

function setPlaying(key: number) {
  playing = key;
  for (const l of listeners) l();
}

function subscribe(l: () => void) {
  listeners.add(l);
  return () => {
    listeners.delete(l);
  };
}

/** Where YouTube's player, without its cookies, plays a video. */
function player(v: Video): string {
  const q = new URLSearchParams({ autoplay: "1", playsinline: "1", rel: "0" });
  if (v.start) q.set("start", String(v.start));
  return `https://www.youtube-nocookie.com/embed/${encodeURIComponent(v.id)}?${q}`;
}

/** 65 → "1:05", 3723 → "1:02:03". */
function clock(s: number): string {
  const h = Math.floor(s / 3600);
  const m = Math.floor((s % 3600) / 60);
  const ss = String(s % 60).padStart(2, "0");
  return h ? `${h}:${String(m).padStart(2, "0")}:${ss}` : `${m}:${ss}`;
}

/**
 * A video a twt links, in a box of the video's shape that never changes
 * size. It shows the video's still, from the pod, until the reader plays
 * it: only then does the browser ask YouTube for anything.
 */
export function VideoEmbed({ video }: { video: Video }) {
  const [key] = useState(() => ++keys);
  const on = useSyncExternalStore(subscribe, () => playing === key);
  const frame = useRef<HTMLIFrameElement>(null);
  // A box that goes away while playing takes the video with it.
  useEffect(
    () => () => {
      if (playing === key) setPlaying(0);
    },
    [key],
  );
  // The keyboard follows into the player, as the button it had is gone.
  useEffect(() => {
    if (on) frame.current?.focus();
  }, [on]);
  if (video.provider !== "youtube") return null;
  const title = video.title || "YouTube video";
  return (
    <div
      className={cn(
        "@container relative overflow-hidden rounded-card border border-line-card bg-black bg-clip-padding",
        video.vertical ? "aspect-9/16 w-[min(100%,15rem)]" : "aspect-video w-full",
      )}
    >
      {on ? (
        <iframe
          ref={frame}
          src={player(video)}
          title={title}
          allow="autoplay; encrypted-media; fullscreen; picture-in-picture"
          allowFullScreen
          // The pod sends no referrer elsewhere; YouTube's player won't
          // play without one, and the pod's address is all it gets.
          referrerPolicy="strict-origin"
          sandbox="allow-scripts allow-same-origin allow-popups allow-popups-to-escape-sandbox allow-presentation"
          className="absolute inset-0 size-full border-0"
        />
      ) : (
        <button
          type="button"
          onClick={(e) => {
            e.stopPropagation(); // not the twt's own click
            setPlaying(key);
          }}
          className="group/video absolute inset-0 size-full cursor-pointer text-left focus-visible:outline-offset-[-3px]"
        >
          {/* Its name is the words it shows, after what it does. */}
          <span className="sr-only">Play {!video.title && title}</span>
          {video.thumb && (
            <Picture
              src={video.thumb}
              alt=""
              loading="lazy"
              decoding="async"
              fallback={null}
              className="absolute inset-0 size-full object-cover"
            />
          )}
          {video.title && (
            <span aria-hidden className="absolute inset-x-0 bottom-0 h-3/5 bg-linear-to-t from-black/80 via-black/35 to-transparent" />
          )}
          <span
            aria-hidden
            className={cn(
              "absolute top-1/2 left-1/2 grid size-14 -translate-1/2 place-items-center rounded-full",
              "bg-black/60 text-white ring-1 ring-white/20 backdrop-blur-sm transition-colors duration-150",
              "group-hover/video:bg-accent group-hover/video:text-on-accent group-hover/video:ring-transparent",
            )}
          >
            <Play className="ml-0.5 size-6 fill-current" strokeWidth={1.5} />
          </span>
          {video.title && (
            // Below the play button: one line in a phone's narrow box,
            // where two would reach it. The padding sits outside the
            // clamp, which clips at its padding's edge.
            <span className="absolute inset-x-0 bottom-0 px-3.5 pb-3">
              <span
                className={cn(
                  "block font-medium text-small text-white",
                  video.vertical ? "line-clamp-3" : "line-clamp-1 @min-[18rem]:line-clamp-2",
                )}
              >
                {video.title}
              </span>
            </span>
          )}
          <span className="absolute top-2.5 left-2.5 rounded-mark bg-black/60 px-1.5 py-0.5 font-mono text-meta text-white/80 backdrop-blur-sm">
            youtube.com{video.start ? ` · from ${clock(video.start)}` : ""}
          </span>
        </button>
      )}
    </div>
  );
}
