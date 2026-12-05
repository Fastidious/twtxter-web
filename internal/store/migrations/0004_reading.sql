-- Reading depth: the divider, filters, search, archives, certificate
-- review and link previews.

-- "N new since you left": when the person's last visit ended (their last
-- open tab closed), and the end of the visit before the current one, which
-- the divider counts from. Unix milliseconds; 0 for never.
ALTER TABLE users ADD COLUMN session_end INTEGER NOT NULL DEFAULT 0;
ALTER TABLE users ADD COLUMN visit_since INTEGER NOT NULL DEFAULT 0;

-- Filters hide or dim the twts of others that match: a keyword (any case)
-- or a regular expression (Go's syntax), as twtxter's [[filters]].
CREATE TABLE filters (
	id INTEGER PRIMARY KEY,
	user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	kind TEXT NOT NULL, -- keyword | regex
	value TEXT NOT NULL,
	action TEXT NOT NULL, -- hide | dim
	created_at INTEGER NOT NULL,
	UNIQUE (user_id, kind, value)
);

-- Conversations a person muted, by root hash.
CREATE TABLE thread_mutes (
	user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	root TEXT NOT NULL,
	created_at INTEGER NOT NULL,
	PRIMARY KEY (user_id, root)
) WITHOUT ROWID;

-- Full-text search over twts. Markdown punctuation and U+2028 line breaks
-- separate words like spaces do, so both read as plain words.
CREATE VIRTUAL TABLE twts_fts USING fts5(text, content = 'twts', content_rowid = 'id',
	tokenize = 'unicode61 remove_diacritics 2');
INSERT INTO twts_fts (twts_fts) VALUES ('rebuild');
CREATE TRIGGER twts_fts_insert AFTER INSERT ON twts BEGIN
	INSERT INTO twts_fts (rowid, text) VALUES (new.id, new.text);
END;
CREATE TRIGGER twts_fts_delete AFTER DELETE ON twts BEGIN
	INSERT INTO twts_fts (twts_fts, rowid, text) VALUES ('delete', old.id, old.text);
END;
CREATE TRIGGER twts_fts_update AFTER UPDATE OF text ON twts BEGIN
	INSERT INTO twts_fts (twts_fts, rowid, text) VALUES ('delete', old.id, old.text);
	INSERT INTO twts_fts (rowid, text) VALUES (new.id, new.text);
END;

-- Archives load on demand, a file at a time: the next one to fetch, ''
-- before the first, '-' once the chain ends.
ALTER TABLE feeds ADD COLUMN archive_next TEXT NOT NULL DEFAULT '';

-- When a Gemini certificate was first trusted, for its review.
ALTER TABLE tls_pins ADD COLUMN trusted_at INTEGER NOT NULL DEFAULT 0;

-- Link previews: a page's OpenGraph card, fetched once by the pod.
CREATE TABLE link_previews (
	url TEXT PRIMARY KEY,
	site TEXT NOT NULL DEFAULT '',
	title TEXT NOT NULL DEFAULT '',
	description TEXT NOT NULL DEFAULT '',
	image TEXT NOT NULL DEFAULT '',
	-- ok, or none when the page had no card or couldn't be fetched.
	status TEXT NOT NULL,
	fetched_at INTEGER NOT NULL
) WITHOUT ROWID;
