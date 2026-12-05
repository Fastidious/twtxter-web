-- A link an admin made for someone to choose a new password: good once,
-- for a day, and only the latest one per account.
CREATE TABLE password_resets (
	-- sha256 of the token in the link's fragment.
	token_hash BLOB PRIMARY KEY,
	user_id INTEGER NOT NULL UNIQUE REFERENCES users(id) ON DELETE CASCADE,
	created_by INTEGER REFERENCES users(id) ON DELETE SET NULL,
	expires_at INTEGER NOT NULL
) WITHOUT ROWID;
