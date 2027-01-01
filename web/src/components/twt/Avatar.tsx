import { useState } from "react";
import type { FeedRef } from "@/api/types.gen";
import { cn } from "@/lib/cn";
import { useBroken } from "../ui/Picture";
import { useInk } from "./ink";

type AvatarFeed = Pick<FeedRef, "avatar" | "colorSeed" | "nick" | "url">;

/**
 * A feed's avatar: a square with softened corners, the way twtxter draws
 * them. Small images (most twtxt avatars, and the generated ones) keep hard
 * pixel edges. Without one, a silhouette in the author's colors is drawn.
 */
export function Avatar({ feed, size = 40, className }: { feed: AvatarFeed; size?: number; className?: string }) {
  const [failed, fail] = useBroken(feed.avatar);
  const [pixel, setPixel] = useState(true);
  const radius = Math.max(4, Math.round(size * 0.24));
  const style = {
    width: size,
    height: size,
    borderRadius: radius,
    outline: "1px solid color-mix(in oklab, var(--tx-text) 18%, transparent)",
    outlineOffset: -1,
  };
  if (!feed.avatar || failed) {
    return <Silhouette feed={feed} size={size} radius={radius} className={className} />;
  }
  return (
    <img
      src={feed.avatar}
      alt=""
      width={size}
      height={size}
      loading="lazy"
      decoding="async"
      draggable={false}
      onError={fail}
      onLoad={(e) => setPixel(e.currentTarget.naturalWidth <= 128)}
      className={cn("shrink-0 bg-surface-2 object-cover", pixel && "pixelated", className)}
      style={style}
    />
  );
}

const figure = ["........", "...##...", "..####..", "..####..", "...##...", "........", ".######.", "########"];
const pixels = figure.flatMap((row, y) => [...row].flatMap((c, x) => (c === "#" ? [{ id: `${x}-${y}`, x, y }] : [])));

function Silhouette({ feed, size, radius, className }: { feed: AvatarFeed; size: number; radius: number; className?: string }) {
  const ink = useInk(feed.colorSeed, feed.url);
  const id = `sil-${feed.colorSeed}`;
  return (
    <svg
      viewBox="0 0 8 8"
      width={size}
      height={size}
      aria-hidden
      shapeRendering="crispEdges"
      className={cn("shrink-0", className)}
      style={{ borderRadius: radius }}
    >
      <defs>
        <linearGradient id={id} x1="0" y1="0" x2="1" y2="1">
          <stop offset="0" stopColor={`color-mix(in oklab, ${ink} 72%, black)`} />
          <stop offset="1" stopColor={`color-mix(in oklab, ${ink} 48%, black)`} />
        </linearGradient>
      </defs>
      <rect width="8" height="8" fill={`url(#${id})`} />
      {pixels.map((p) => (
        <rect key={p.id} x={p.x} y={p.y} width="1" height="1" fill={`color-mix(in oklab, ${ink} 45%, white)`} />
      ))}
    </svg>
  );
}
