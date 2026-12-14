package store

import (
	"context"
	"database/sql"
	"encoding/json"
)

// Change is a twt that arrived, changed or went.
type Change struct {
	Seq    int64
	FeedID int64
	Hash   string
	// Gone: from its feed, or from the pod. Twt is empty.
	Gone bool
	Twt  Twt
}

// LastChange is the latest change's number, 0 when nothing ever did.
func (s *Store) LastChange(ctx context.Context) (int64, error) {
	var n int64
	err := s.r.QueryRowContext(ctx, "SELECT COALESCE(max(seq), 0) FROM twt_changes").Scan(&n)
	return n, err
}

// Changes are the changes after one number, up to and with another, of
// the twts a person's apps keep: in their own feed, the feeds they follow
// and those of everyone on the pod, the twts that mention or answer them,
// and the conversations they wrote in. A held twt is its author's alone,
// and so is word that it's gone. What else is gone everyone hears, since
// its feed may be too, which would have said whom it was for.
func (s *Store) Changes(ctx context.Context, userID, after, upto int64, limit int) ([]Change, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT c.seq, c.feed_id, c.hash, t.id IS NULL OR t.present = 0,
		COALESCE(t.id, 0), COALESCE(t.hash_version, 0), COALESCE(t.created, 0), COALESCE(t.ts_raw, ''), COALESCE(t.text, ''),
		COALESCE(t.parent, ''), COALESCE(t.root, ''), COALESCE(t.archived, 0), COALESCE(t.first_seen, 0), COALESCE(t.held, 0)
		FROM twt_changes c
		LEFT JOIN feeds f ON f.id = c.feed_id
		LEFT JOIN twts t ON t.feed_id = c.feed_id AND t.hash = c.hash
		LEFT JOIN feeds own ON own.local_user_id = :u
		WHERE c.seq > :after AND c.seq <= :upto AND CASE
			WHEN c.held = 1 THEN f.local_user_id IS :u
			WHEN t.id IS NULL OR t.present = 0 THEN 1
			ELSE f.local_user_id IS NOT NULL
				OR EXISTS (SELECT 1 FROM subscriptions s WHERE s.user_id = :u AND s.feed_id = c.feed_id)
				OR EXISTS (SELECT 1 FROM mentions m WHERE m.twt_id = t.id AND m.norm = own.norm)
				OR (t.parent != '' AND EXISTS (SELECT 1 FROM twts p WHERE p.hash = t.parent AND p.feed_id = own.id))
				OR EXISTS (SELECT 1 FROM twts p WHERE p.root = t.root AND p.feed_id = own.id AND p.present = 1)
			END
		ORDER BY c.seq LIMIT :n`, sql.Named("u", userID), sql.Named("after", after), sql.Named("upto", upto), sql.Named("n", limit))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Change
	for rows.Next() {
		var c Change
		t := &c.Twt
		if err := rows.Scan(&c.Seq, &c.FeedID, &c.Hash, &c.Gone, &t.ID, &t.HashVersion, &t.Created, &t.TsRaw, &t.Text,
			&t.Parent, &t.Root, &t.Archived, &t.FirstSeen, &t.Held); err != nil {
			return nil, err
		}
		if c.Gone {
			c.Twt = Twt{}
		} else {
			t.FeedID, t.Hash, t.Present = c.FeedID, c.Hash, true
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// FeedPage is a feed's twts in the order the pod met them, archived ones
// too, after the one with an id.
func (s *Store) FeedPage(ctx context.Context, userID, feedID, after int64, limit int) ([]Twt, error) {
	return s.twts(ctx, "SELECT "+twtCols+` FROM twts t JOIN feeds f ON f.id = t.feed_id
		WHERE t.feed_id = :feed AND t.id > :after AND t.present = 1 AND (t.held = 0 OR f.local_user_id IS :u) ORDER BY t.id LIMIT :n`,
		sql.Named("u", userID), sql.Named("feed", feedID), sql.Named("after", after), sql.Named("n", limit))
}

// TwtsByHash are the twts with these hashes and, with conversations, all
// the conversations they're in or start.
func (s *Store) TwtsByHash(ctx context.Context, userID int64, hashes []string, conversations bool, limit int) ([]Twt, error) {
	b, _ := json.Marshal(hashes)
	which := "t.hash IN (SELECT value FROM json_each(:h))"
	if conversations {
		which = `t.root IN (SELECT root FROM twts WHERE hash IN (SELECT value FROM json_each(:h)) UNION SELECT value FROM json_each(:h))`
	}
	return s.twts(ctx, "SELECT "+twtCols+" FROM twts t JOIN feeds f ON f.id = t.feed_id WHERE "+which+
		" AND t.present = 1 AND (t.held = 0 OR f.local_user_id IS :u) ORDER BY t.created, t.id LIMIT :n",
		sql.Named("u", userID), sql.Named("h", string(b)), sql.Named("n", limit))
}

// UnreadHashes are the twts a person hasn't read.
func (s *Store) UnreadHashes(ctx context.Context, userID int64) ([]string, error) {
	return s.strings(ctx, s.r, "SELECT DISTINCT t.hash FROM unread x JOIN twts t ON t.id = x.twt_id WHERE x.user_id = ? AND t.present = 1", userID)
}

// BookmarkHashes are the twts a person keeps, the latest kept first.
func (s *Store) BookmarkHashes(ctx context.Context, userID int64) ([]string, error) {
	return s.strings(ctx, s.r, "SELECT t.hash FROM bookmarks b JOIN twts t ON t.id = b.twt_id WHERE b.user_id = ? ORDER BY b.created_at DESC, b.twt_id DESC", userID)
}

// AppFeed is a feed as a person's apps keep it: Kind is own, follow or ""
// and Nick what they called it when following.
type AppFeed struct {
	Feed       Feed
	Kind, Nick string
}

// AppFeeds are the feeds whose every twt a person's apps keep: their own,
// those they follow, and those of everyone on the pod.
func (s *Store) AppFeeds(ctx context.Context, userID int64) ([]AppFeed, error) {
	rows, err := s.r.QueryContext(ctx, "SELECT "+feedCols+`, COALESCE(s.kind, ''), COALESCE(s.nick, '')
		FROM feeds f LEFT JOIN subscriptions s ON s.feed_id = f.id AND s.user_id = ?
		WHERE s.user_id IS NOT NULL OR f.local_user_id IS NOT NULL ORDER BY f.id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AppFeed{}
	for rows.Next() {
		var f AppFeed
		if f.Feed, err = scanFeed(rows, &f.Kind, &f.Nick); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}
