import type { FeedRef } from "@/api/types.gen";

/**
 * A feed's full address, @nick@example.com, with the nick it gave itself.
 * The handle may go on with a path, which isn't part of it.
 */
export const address = (f: FeedRef) => `@${f.ownNick ?? f.nick}@${f.handle.split("/")[0]}`;
