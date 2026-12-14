-- Connected apps keep a copy of what their person reads, and ask what
-- changed since they last did. Each twt has one row here, whose seq moves
-- to the end when the twt arrives, changes, or goes: from its feed, from
-- the pod, or to another feed. A row whose twt is no more says so.
CREATE TABLE twt_changes (
	seq INTEGER PRIMARY KEY AUTOINCREMENT, -- never given twice
	feed_id INTEGER NOT NULL,
	hash TEXT NOT NULL,
	held INTEGER NOT NULL, -- for its author alone, gone or not
	UNIQUE (feed_id, hash)
);

INSERT INTO twt_changes (feed_id, hash, held) SELECT feed_id, hash, held FROM twts ORDER BY id;

-- Each deletes the row, then inserts it: an INSERT OR REPLACE would follow
-- the conflict rule of the statement that fired the trigger instead, and
-- merging feeds uses UPDATE OR IGNORE.
CREATE TRIGGER twt_changes_insert AFTER INSERT ON twts BEGIN
	DELETE FROM twt_changes WHERE feed_id = new.feed_id AND hash = new.hash;
	INSERT INTO twt_changes (feed_id, hash, held) VALUES (new.feed_id, new.hash, new.held);
END;
CREATE TRIGGER twt_changes_update AFTER UPDATE OF feed_id, hash, text, present, archived, held ON twts
	WHEN old.feed_id != new.feed_id OR old.hash != new.hash OR old.text != new.text
		OR old.present != new.present OR old.archived != new.archived OR old.held != new.held
BEGIN
	DELETE FROM twt_changes WHERE feed_id = old.feed_id AND hash = old.hash;
	INSERT INTO twt_changes (feed_id, hash, held) SELECT old.feed_id, old.hash, old.held
		WHERE old.feed_id != new.feed_id OR old.hash != new.hash;
	DELETE FROM twt_changes WHERE feed_id = new.feed_id AND hash = new.hash;
	INSERT INTO twt_changes (feed_id, hash, held) VALUES (new.feed_id, new.hash, new.held);
END;
CREATE TRIGGER twt_changes_delete AFTER DELETE ON twts BEGIN
	DELETE FROM twt_changes WHERE feed_id = old.feed_id AND hash = old.hash;
	INSERT INTO twt_changes (feed_id, hash, held) VALUES (old.feed_id, old.hash, old.held);
END;
