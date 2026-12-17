-- #tags, as twtxter's search.Tag keys them (no #, lower case), so that a
-- search for a tag finds the twts that carry it and not those that only
-- say the word. Triggers keep them with each twt's text through
-- twt_tags(text), a JSON array the store registers with the driver: the
-- sqlite3 shell doesn't have it, so a change to twts made there fails.
-- Backups, VACUUM and integrity checks don't run the triggers.
CREATE TABLE tags (
	tag TEXT NOT NULL,
	twt_id INTEGER NOT NULL REFERENCES twts(id) ON DELETE CASCADE,
	PRIMARY KEY (tag, twt_id)
) WITHOUT ROWID;
CREATE INDEX tags_twt ON tags(twt_id);

CREATE TRIGGER tags_insert AFTER INSERT ON twts BEGIN
	INSERT OR IGNORE INTO tags (tag, twt_id) SELECT value, new.id FROM json_each(twt_tags(new.text));
END;
CREATE TRIGGER tags_update AFTER UPDATE OF text ON twts BEGIN
	DELETE FROM tags WHERE twt_id = old.id;
	INSERT OR IGNORE INTO tags (tag, twt_id) SELECT value, new.id FROM json_each(twt_tags(new.text));
END;

INSERT OR IGNORE INTO tags (tag, twt_id) SELECT j.value, t.id FROM twts t, json_each(twt_tags(t.text)) j WHERE t.text != '';
