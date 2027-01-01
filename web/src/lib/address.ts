import type { User } from "@/api/types.gen";

/** A user's full address, @nick@example.com. The handle may go on with a path, which isn't part of it. */
export const address = (u: User) => `@${u.nick}@${u.feed.handle.split("/")[0]}`;
