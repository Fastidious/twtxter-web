-- Feeds and twts, shared by everyone on the pod, and what each user follows,
-- has read and keeps. Times are Unix milliseconds.

CREATE TABLE feeds (
	id INTEGER PRIMARY KEY,
	-- The URL as followed, and its twtxt.NormalizeFeedURL form, which
	-- decides whether two URLs are the same feed.
	url TEXT NOT NULL,
	norm TEXT NOT NULL UNIQUE,
	-- The pod user whose feed this is; the pod never fetches those.
	local_user_id INTEGER UNIQUE REFERENCES users(id) ON DELETE CASCADE,

	-- From the feed's metadata at the last fetch.
	hash_url TEXT NOT NULL DEFAULT '', -- the first "# url": twt hashes use it
	nick TEXT NOT NULL DEFAULT '',
	description TEXT NOT NULL DEFAULT '',
	avatar TEXT NOT NULL DEFAULT '', -- resolved against the feed URL
	kind TEXT NOT NULL DEFAULT '', -- "# type": bot, rss, …
	links TEXT NOT NULL DEFAULT '[]', -- JSON [{title, url}]
	following INTEGER NOT NULL DEFAULT 0, -- "# following", else its "# follow" lines
	prev TEXT NOT NULL DEFAULT '', -- "# prev": it has an archive
	refresh INTEGER NOT NULL DEFAULT 0, -- "# refresh", in seconds

	-- Fetching.
	etag TEXT NOT NULL DEFAULT '',
	last_modified TEXT NOT NULL DEFAULT '',
	last_fetch INTEGER NOT NULL DEFAULT 0,
	next_fetch INTEGER NOT NULL DEFAULT 0,
	failures INTEGER NOT NULL DEFAULT 0,
	status TEXT NOT NULL DEFAULT 'new', -- new | ok | error | gone
	error TEXT NOT NULL DEFAULT '',
	-- Where a permanent redirect points. The feed's URL only changes when a
	-- follower accepts it.
	redirect TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL
);
CREATE INDEX feeds_due ON feeds(next_fetch) WHERE local_user_id IS NULL;

-- The last body fetched, for "view source".
CREATE TABLE feed_bodies (
	feed_id INTEGER PRIMARY KEY REFERENCES feeds(id) ON DELETE CASCADE,
	body BLOB NOT NULL
);

-- The feed's "# follow" lines: who it follows, for suggestions, follower
-- counts and "follows you".
CREATE TABLE feed_follows (
	feed_id INTEGER NOT NULL REFERENCES feeds(id) ON DELETE CASCADE,
	nick TEXT NOT NULL,
	url TEXT NOT NULL,
	norm TEXT NOT NULL,
	PRIMARY KEY (feed_id, norm)
) WITHOUT ROWID;
CREATE INDEX feed_follows_target ON feed_follows(norm);

CREATE TABLE twts (
	id INTEGER PRIMARY KEY,
	feed_id INTEGER NOT NULL REFERENCES feeds(id) ON DELETE CASCADE,
	hash TEXT NOT NULL,
	hash_version INTEGER NOT NULL,
	created INTEGER NOT NULL,
	ts_raw TEXT NOT NULL,
	text TEXT NOT NULL,
	-- The hash in the twt's subject: the twt it answers.
	parent TEXT NOT NULL DEFAULT '',
	-- Where its conversation starts: the oldest ancestor the pod knows, or
	-- the hash of the first one it doesn't.
	root TEXT NOT NULL,
	-- Gone from the feed (edited or deleted) since the pod first saw it.
	present INTEGER NOT NULL DEFAULT 1,
	archived INTEGER NOT NULL DEFAULT 0,
	first_seen INTEGER NOT NULL,
	UNIQUE (feed_id, hash)
);
CREATE INDEX twts_hash ON twts(hash);
CREATE INDEX twts_parent ON twts(parent) WHERE parent != '';
CREATE INDEX twts_root ON twts(root);
CREATE INDEX twts_feed_time ON twts(feed_id, created DESC, id DESC);
CREATE INDEX twts_time ON twts(created DESC, id DESC);

-- Feeds a twt mentions, by normalized URL.
CREATE TABLE mentions (
	norm TEXT NOT NULL,
	twt_id INTEGER NOT NULL REFERENCES twts(id) ON DELETE CASCADE,
	PRIMARY KEY (norm, twt_id)
) WITHOUT ROWID;
CREATE INDEX mentions_twt ON mentions(twt_id);

-- own: the user's feed; follow: in their timeline.
CREATE TABLE subscriptions (
	user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	feed_id INTEGER NOT NULL REFERENCES feeds(id) ON DELETE CASCADE,
	kind TEXT NOT NULL,
	nick TEXT NOT NULL DEFAULT '', -- what the user called it when following
	created_at INTEGER NOT NULL,
	PRIMARY KEY (user_id, feed_id)
) WITHOUT ROWID;
CREATE INDEX subscriptions_feed ON subscriptions(feed_id, kind);

-- What each user hasn't read yet. A twt is unread for someone when it
-- reaches them: filled as twts arrive, emptied as they're read, so counts
-- and "mark all read" cost what's unread, not the whole history.
CREATE TABLE unread (
	user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	twt_id INTEGER NOT NULL REFERENCES twts(id) ON DELETE CASCADE,
	PRIMARY KEY (user_id, twt_id)
) WITHOUT ROWID;

CREATE TABLE bookmarks (
	user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	twt_id INTEGER NOT NULL REFERENCES twts(id) ON DELETE CASCADE,
	created_at INTEGER NOT NULL,
	PRIMARY KEY (user_id, twt_id)
) WITHOUT ROWID;

CREATE TABLE mutes (
	user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	feed_id INTEGER NOT NULL REFERENCES feeds(id) ON DELETE CASCADE,
	PRIMARY KEY (user_id, feed_id)
) WITHOUT ROWID;

-- Tokens in the multi-follower User-Agent's whoFollows URL. A new one
-- each hour; each answers for a day.
CREATE TABLE who_follows (
	token TEXT PRIMARY KEY,
	feed_id INTEGER NOT NULL REFERENCES feeds(id) ON DELETE CASCADE,
	created_at INTEGER NOT NULL
) WITHOUT ROWID;
CREATE INDEX who_follows_feed ON who_follows(feed_id, created_at);

-- Gemini certificates, trusted on first use (fetch.PinStore).
CREATE TABLE tls_pins (
	server TEXT PRIMARY KEY,
	fingerprint TEXT NOT NULL,
	not_after INTEGER NOT NULL,
	pending TEXT NOT NULL DEFAULT '', -- a different certificate, to review
	pending_not_after INTEGER NOT NULL DEFAULT 0
) WITHOUT ROWID;
