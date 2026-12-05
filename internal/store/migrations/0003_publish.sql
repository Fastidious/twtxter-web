-- Writing: the pod hosts its people's feeds.

-- A held twt waits here, not in its feed file, until the hold ends: only
-- its author sees it, and its hash is known from the start.
ALTER TABLE twts ADD COLUMN held INTEGER NOT NULL DEFAULT 0;
-- When a person's held twts go out, in Unix milliseconds; 0 for none.
ALTER TABLE users ADD COLUMN hold_until INTEGER NOT NULL DEFAULT 0;

-- Other addresses of a feed the pod hosts: its verified custom domains,
-- and an imported feed's original address, which stays its identity.
CREATE TABLE feed_aliases (
	norm TEXT PRIMARY KEY,
	url TEXT NOT NULL,
	feed_id INTEGER NOT NULL REFERENCES feeds(id) ON DELETE CASCADE
);
CREATE INDEX feed_aliases_feed ON feed_aliases(feed_id);

-- Custom domains: host serves its owner's feed at feed_path once verified,
-- by a DNS TXT record at _twtxter.<host> or by an admin.
CREATE TABLE domains (
	host TEXT PRIMARY KEY,
	user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	feed_path TEXT NOT NULL,
	token TEXT NOT NULL,
	verified_at INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL
);
CREATE INDEX domains_user ON domains(user_id);

-- The admin's publish hook, run after a person's feed changes.
CREATE TABLE hook_runs (
	id INTEGER PRIMARY KEY,
	user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	action TEXT NOT NULL,
	started_at INTEGER NOT NULL,
	duration_ms INTEGER NOT NULL,
	ok INTEGER NOT NULL,
	output TEXT NOT NULL
);
CREATE INDEX hook_runs_user ON hook_runs(user_id, started_at DESC);
