import { AtSign, Bookmark, Compass, House, Inbox, MessagesSquare, Search, Users, UsersRound } from "lucide-react";
import type { ComponentType } from "react";
import type { Counts } from "@/api/types.gen";

export type NavItem = {
  to: string;
  label: string;
  icon: ComponentType<{ className?: string; strokeWidth?: number }>;
  key: string;
  count?: Exclude<keyof Counts, "admin">;
  /** Its count is read out as "unread", not "new". */
  loud?: boolean;
};

/** The views, in twtxter's order: 1 to 8 switch between them, and 9 to Unread, which twtxter doesn't have. */
export const nav: NavItem[] = [
  { to: "/", label: "Timeline", icon: House, key: "1", count: "timeline" },
  { to: "/unread", label: "Unread", icon: Inbox, key: "9", count: "unread" },
  { to: "/mentions", label: "Mentions", icon: AtSign, key: "2", count: "mentions", loud: true },
  { to: "/conversations", label: "Conversations", icon: MessagesSquare, key: "3" },
  { to: "/pod", label: "Pod", icon: UsersRound, key: "4", count: "pod" },
  { to: "/bookmarks", label: "Bookmarks", icon: Bookmark, key: "5" },
  { to: "/discover", label: "Discover", icon: Compass, key: "6" },
  { to: "/following", label: "Following", icon: Users, key: "7" },
  { to: "/search", label: "Search", icon: Search, key: "8" },
];

/** A reader's views, signed out on a pod open to readers. */
export const readerNav: NavItem[] = [
  { to: "/", label: "Timeline", icon: House, key: "1" },
  { to: "/conversations", label: "Conversations", icon: MessagesSquare, key: "2" },
];
