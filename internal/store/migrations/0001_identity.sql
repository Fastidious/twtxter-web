-- Accounts, sessions and invites. Times are Unix milliseconds.

CREATE TABLE users (
	id INTEGER PRIMARY KEY,
	-- Fixed: it's in the user's feed URL, so in their twts' hashes.
	nick TEXT NOT NULL UNIQUE,
	-- An argon2id PHC string; empty for an account that can't sign in.
	password_hash TEXT NOT NULL DEFAULT '',
	is_admin INTEGER NOT NULL DEFAULT 0,
	invited_by INTEGER REFERENCES users(id) ON DELETE SET NULL,
	-- How many more people the user may invite. Admins have no limit.
	invite_quota INTEGER NOT NULL DEFAULT 0,
	follows_public INTEGER NOT NULL DEFAULT 1,
	created_at INTEGER NOT NULL,
	disabled_at INTEGER
);

CREATE TABLE sessions (
	-- sha256 of the token in the cookie, so a copy of the database signs
	-- nobody in.
	token_hash BLOB PRIMARY KEY,
	user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	created_at INTEGER NOT NULL,
	seen_at INTEGER NOT NULL,
	expires_at INTEGER NOT NULL,
	user_agent TEXT NOT NULL DEFAULT '',
	ip TEXT NOT NULL DEFAULT ''
) WITHOUT ROWID;
CREATE INDEX sessions_user ON sessions(user_id);
CREATE INDEX sessions_expiry ON sessions(expires_at);

CREATE TABLE invites (
	id INTEGER PRIMARY KEY,
	-- sha256 of the code in the link; the link is shown once.
	code_hash BLOB NOT NULL UNIQUE,
	created_by INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	created_at INTEGER NOT NULL,
	expires_at INTEGER NOT NULL,
	used_by INTEGER REFERENCES users(id) ON DELETE SET NULL,
	used_at INTEGER,
	revoked_at INTEGER
);
CREATE INDEX invites_creator ON invites(created_by, created_at DESC);

CREATE TABLE user_settings (
	user_id INTEGER PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
	json TEXT NOT NULL
);

CREATE TABLE pod_kv (
	key TEXT PRIMARY KEY,
	value BLOB NOT NULL
) WITHOUT ROWID;
