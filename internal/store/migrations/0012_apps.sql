-- Apps connected to an account, such as twtxter in a terminal: someone
-- signed in approved each, and it keeps a token in place of a session.
CREATE TABLE apps (
	id INTEGER PRIMARY KEY,
	user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	-- sha256 of the token, so a copy of the database connects nobody.
	token_hash BLOB NOT NULL UNIQUE,
	name TEXT NOT NULL,
	created_at INTEGER NOT NULL,
	used_at INTEGER NOT NULL DEFAULT 0,
	ip TEXT NOT NULL DEFAULT '' -- where it was last used from
);
CREATE INDEX apps_user ON apps(user_id);
