-- Deleting an account: an admin deletes a disabled one, with its feed, and
-- the publish hook runs once more to remove the feed's copies. So a run of
-- the hook outlives the account it ran for, and keeps whose feed it was.

CREATE TABLE hook_runs_new (
	id INTEGER PRIMARY KEY,
	-- NULL once the account is deleted.
	user_id INTEGER REFERENCES users(id) ON DELETE SET NULL,
	nick TEXT NOT NULL,
	action TEXT NOT NULL,
	started_at INTEGER NOT NULL,
	duration_ms INTEGER NOT NULL,
	ok INTEGER NOT NULL,
	output TEXT NOT NULL
);
INSERT INTO hook_runs_new (id, user_id, nick, action, started_at, duration_ms, ok, output)
	SELECT h.id, h.user_id, u.nick, h.action, h.started_at, h.duration_ms, h.ok, h.output
	FROM hook_runs h JOIN users u ON u.id = h.user_id;
DROP TABLE hook_runs;
ALTER TABLE hook_runs_new RENAME TO hook_runs;
CREATE INDEX hook_runs_user ON hook_runs(user_id, started_at DESC);
