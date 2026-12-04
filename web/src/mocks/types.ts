import type { Feed, LinkPreview, Pod, ReplyPrefill, Settings, Suggestion, Twt, User } from "@/api/types.gen";

/** A twt in the mock snapshot, with its reply prefills precomputed in Go. */
export type MockTwt = Twt & { reply: ReplyPrefill; branchReply: ReplyPrefill };

/** What tools/mocksnap writes (web/src/mocks/data/snapshot.json). */
export interface Snapshot {
  generatedAt: number;
  sessionEnd: number;
  pod: Pod;
  user: User;
  settings: Settings;
  feeds: Feed[];
  feedFollows: Record<string, number[]>;
  twts: MockTwt[];
  held?: MockTwt;
  holdIn: number;
  suggestions: Suggestion[];
  bookmarks: string[];
  raw: Record<string, string>;
  previews: Record<string, LinkPreview>;
}
