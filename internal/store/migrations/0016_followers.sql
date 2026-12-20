-- Who follows the people here: the feeds whose "# follow" lines name
-- theirs, and those named by whoever fetches their feed, in the
-- User-Agent or the whoFollows list it links to. Which of them confirm it
-- isn't kept: feed_follows says so, as it does for follower counts.
CREATE TABLE followers (
	user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	-- The follower's feed, by its main address when the pod has it.
	norm TEXT NOT NULL,
	url TEXT NOT NULL,
	nick TEXT NOT NULL,
	-- When they were first seen following; 0 is before the pod kept track.
	first_seen INTEGER NOT NULL,
	-- When a request for the feed last named them; 0 is never.
	last_seen INTEGER NOT NULL DEFAULT 0,
	-- When their feed was last looked at.
	checked_at INTEGER NOT NULL DEFAULT 0,
	-- When the list first showed them, and when they were announced or
	-- ruled old news; 0 is not yet.
	seen_at INTEGER NOT NULL DEFAULT 0,
	told_at INTEGER NOT NULL DEFAULT 0,
	-- Since when their feed is gone; 0 when it isn't.
	lost_at INTEGER NOT NULL DEFAULT 0,
	-- When they stopped following; 0 while they do. Kept a year, so that
	-- coming back is no news.
	left_at INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (user_id, norm)
) WITHOUT ROWID;
CREATE INDEX followers_norm ON followers(norm);

-- Until when the followers found are old ones the pod only now gets to
-- see: a week from now, and from any import or new domain.
ALTER TABLE users ADD COLUMN followers_quiet_until INTEGER NOT NULL DEFAULT 0;
UPDATE users SET followers_quiet_until = (unixepoch() + 7 * 86400) * 1000;

INSERT OR IGNORE INTO followers (user_id, norm, url, nick, first_seen, checked_at, seen_at, told_at)
	SELECT own.local_user_id, f.norm, f.url, f.nick, 0, f.last_fetch, unixepoch() * 1000, unixepoch() * 1000
	FROM feed_follows ff JOIN feeds f ON f.id = ff.feed_id
	JOIN feeds own ON own.norm = ff.norm OR own.id = (SELECT a.feed_id FROM feed_aliases a WHERE a.norm = ff.norm)
	WHERE own.local_user_id IS NOT NULL AND own.id != f.id;
