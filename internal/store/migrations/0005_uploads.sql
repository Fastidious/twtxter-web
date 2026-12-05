-- Uploads: the images people attach to twts, kept as data/media/<id>.<ext>
-- and served at <public_url>/media/<id>.<ext>. An upload nobody attached
-- within a day is deleted.
CREATE TABLE uploads (
	id TEXT PRIMARY KEY,
	user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	ext TEXT NOT NULL, -- jpg | png | gif
	width INTEGER NOT NULL,
	height INTEGER NOT NULL,
	bytes INTEGER NOT NULL,
	created_at INTEGER NOT NULL,
	used_at INTEGER NOT NULL DEFAULT 0 -- first attached to a twt; 0: not yet
);
CREATE INDEX uploads_unused ON uploads (created_at) WHERE used_at = 0;
