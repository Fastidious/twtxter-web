package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"sort"
	"time"
)

// Feed is a feed the pod knows: followed by someone on it, mentioned, or a
// user's own.
type Feed struct {
	ID          int64
	URL, Norm   string
	LocalUserID int64

	HashURL, Nick, Description, Avatar, Kind string
	Links                                    []Link
	Following                                int
	Prev                                     string
	Refresh                                  int64

	ETag, LastModified   string
	LastFetch, NextFetch int64
	Failures             int
	Status, Error        string
	Redirect             string
	CreatedAt            int64
}

// Link is a "# link" of a feed.
type Link struct {
	Title string `json:"title"`
	URL   string `json:"url"`
}

// Follow is a "# follow" line.
type Follow struct {
	Nick, URL, Norm string
}

// Bot reports whether the feed calls itself automated.
func (f Feed) Bot() bool { return f.Kind == "bot" || f.Kind == "rss" }

// feedCols are a feed's columns, from the table named f.
const feedCols = "f.id, f.url, f.norm, COALESCE(f.local_user_id, 0), f.hash_url, f.nick, f.description, f.avatar, f.kind, f.links, f.following, " +
	"f.prev, f.refresh, f.etag, f.last_modified, f.last_fetch, f.next_fetch, f.failures, f.status, f.error, f.redirect, f.created_at"

func scanFeed(row scanner, extra ...any) (Feed, error) {
	var f Feed
	var links string
	dest := []any{&f.ID, &f.URL, &f.Norm, &f.LocalUserID, &f.HashURL, &f.Nick, &f.Description, &f.Avatar, &f.Kind, &links, &f.Following,
		&f.Prev, &f.Refresh, &f.ETag, &f.LastModified, &f.LastFetch, &f.NextFetch, &f.Failures, &f.Status, &f.Error, &f.Redirect, &f.CreatedAt}
	if err := row.Scan(append(dest, extra...)...); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return f, ErrNotFound
		}
		return f, err
	}
	_ = json.Unmarshal([]byte(links), &f.Links)
	return f, nil
}

// FeedByID returns a feed.
func (s *Store) FeedByID(ctx context.Context, id int64) (Feed, error) {
	return scanFeed(s.r.QueryRowContext(ctx, "SELECT "+feedCols+" FROM feeds f WHERE id = ?", id))
}

// FeedByNorm returns the feed with a normalized URL.
// FeedByNorm finds a feed by its normalized address, or one of a pod
// feed's other addresses.
func (s *Store) FeedByNorm(ctx context.Context, norm string) (Feed, error) {
	return scanFeed(s.r.QueryRowContext(ctx, "SELECT "+feedCols+` FROM feeds f WHERE f.norm = ?1
		UNION ALL SELECT `+feedCols+` FROM feed_aliases a JOIN feeds f ON f.id = a.feed_id WHERE a.norm = ?1 LIMIT 1`, norm))
}

// LocalFeed returns a user's own feed.
func (s *Store) LocalFeed(ctx context.Context, userID int64) (Feed, error) {
	return scanFeed(s.r.QueryRowContext(ctx, "SELECT "+feedCols+" FROM feeds f WHERE local_user_id = ?", userID))
}

// FeedsByID returns the feeds with these ids.
func (s *Store) FeedsByID(ctx context.Context, ids []int64) (map[int64]Feed, error) {
	out := map[int64]Feed{}
	if len(ids) == 0 {
		return out, nil
	}
	b, _ := json.Marshal(ids)
	rows, err := s.r.QueryContext(ctx, "SELECT "+feedCols+" FROM feeds f WHERE id IN (SELECT value FROM json_each(?))", string(b))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		f, err := scanFeed(rows)
		if err != nil {
			return nil, err
		}
		out[f.ID] = f
	}
	return out, rows.Err()
}

// FeedName is what telling feeds apart by nick needs.
type FeedName struct {
	ID        int64
	URL, Nick string
	Local     bool
}

// FeedNames lists every feed's nick.
func (s *Store) FeedNames(ctx context.Context) ([]FeedName, error) {
	rows, err := s.r.QueryContext(ctx, "SELECT id, url, nick, local_user_id IS NOT NULL FROM feeds")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []FeedName
	for rows.Next() {
		var n FeedName
		if err := rows.Scan(&n.ID, &n.URL, &n.Nick, &n.Local); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// EnsureFeed returns the feed with url's normalized form, adding it with
// url when it's new.
func (s *Store) EnsureFeed(ctx context.Context, url, norm string, now time.Time) (Feed, error) {
	// Another address of a feed the pod hosts.
	if f, err := scanFeed(s.w.QueryRowContext(ctx, "SELECT "+feedCols+" FROM feed_aliases a JOIN feeds f ON f.id = a.feed_id WHERE a.norm = ?", norm)); err == nil {
		return f, nil
	} else if !errors.Is(err, ErrNotFound) {
		return Feed{}, err
	}
	if _, err := s.w.ExecContext(ctx, "INSERT INTO feeds (url, norm, created_at) VALUES (?, ?, ?) ON CONFLICT (norm) DO NOTHING",
		url, norm, ms(now)); err != nil {
		return Feed{}, err
	}
	return scanFeed(s.w.QueryRowContext(ctx, "SELECT "+feedCols+" FROM feeds f WHERE norm = ?", norm))
}

// EnsureLocalFeed gives a user their own feed, which they're subscribed to
// as "own".
func (s *Store) EnsureLocalFeed(ctx context.Context, userID int64, url, norm, nick string, now time.Time) (Feed, error) {
	err := s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO feeds (url, norm, local_user_id, hash_url, nick, status, created_at) VALUES (?, ?, ?, ?, ?, 'ok', ?)
			ON CONFLICT (norm) DO UPDATE SET local_user_id = excluded.local_user_id, nick = excluded.nick`, url, norm, userID, url, nick, ms(now)); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO subscriptions (user_id, feed_id, kind, created_at)
			SELECT ?, id, 'own', ? FROM feeds WHERE norm = ? ON CONFLICT DO UPDATE SET kind = 'own'`, userID, ms(now), norm)
		return err
	})
	if err != nil {
		return Feed{}, err
	}
	return s.LocalFeed(ctx, userID)
}

// DueFeeds returns followed feeds whose next fetch is due, soonest first.
func (s *Store) DueFeeds(ctx context.Context, now time.Time, limit int) ([]Feed, error) {
	rows, err := s.r.QueryContext(ctx, "SELECT "+feedCols+` FROM feeds f WHERE local_user_id IS NULL AND next_fetch <= ?
		AND EXISTS (SELECT 1 FROM subscriptions s WHERE s.feed_id = f.id AND s.kind = 'follow')
		ORDER BY next_fetch LIMIT ?`, ms(now), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Feed
	for rows.Next() {
		f, err := scanFeed(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// NextDue is when the next followed feed is due; ok is false when nobody
// follows anything.
func (s *Store) NextDue(ctx context.Context) (at time.Time, ok bool, err error) {
	var v sql.NullInt64
	err = s.r.QueryRowContext(ctx, `SELECT min(next_fetch) FROM feeds f WHERE local_user_id IS NULL
		AND EXISTS (SELECT 1 FROM subscriptions s WHERE s.feed_id = f.id AND s.kind = 'follow')`).Scan(&v)
	if err != nil || !v.Valid {
		return time.Time{}, false, err
	}
	return time.UnixMilli(v.Int64), true, nil
}

// FetchDue moves a feed's next fetch to now, as when someone follows it.
func (s *Store) FetchDue(ctx context.Context, feedID int64, now time.Time) error {
	_, err := s.w.ExecContext(ctx, "UPDATE feeds SET next_fetch = min(next_fetch, ?) WHERE id = ?", ms(now), feedID)
	return err
}

// FetchFailed records a failed fetch: status is error, or gone for a feed
// the server says isn't there.
func (s *Store) FetchFailed(ctx context.Context, feedID int64, status, errText string, at, next time.Time) error {
	_, err := s.w.ExecContext(ctx, "UPDATE feeds SET status = ?, error = ?, failures = failures + 1, last_fetch = ?, next_fetch = ? WHERE id = ?",
		status, truncate(errText, 300), ms(at), ms(next), feedID)
	return err
}

// FetchUnchanged records a fetch that found the feed as it was.
func (s *Store) FetchUnchanged(ctx context.Context, feedID int64, redirect string, at, next time.Time) error {
	_, err := s.w.ExecContext(ctx, "UPDATE feeds SET status = 'ok', error = '', failures = 0, redirect = ?, last_fetch = ?, next_fetch = ? WHERE id = ?",
		redirect, ms(at), ms(next), feedID)
	return err
}

// FeedMeta is what a fetch learned about a feed.
type FeedMeta struct {
	HashURL, Nick, Description, Avatar, Kind string
	Links                                    []Link
	Following                                int
	Prev                                     string
	Refresh                                  int64
	Follows                                  []Follow
}

// NewTwt is a twt as parsed from a feed.
type NewTwt struct {
	Hash     string
	Version  int
	Created  time.Time
	TsRaw    string
	Text     string
	Parent   string
	Mentions []string // normalized feed URLs
}

// Fetched describes a successful fetch.
type Fetched struct {
	ETag, LastModified string
	Redirect           string
	At, Next           time.Time
	// First is the feed's first fetch: its twts are its history, not
	// news, so only recent mentions and replies arrive unread.
	First bool
}

// HistoryUnread is how far back a feed's history still brings mentions
// and replies unread.
const HistoryUnread = 7 * 24 * time.Hour

// fanOut makes new twts unread for those they reach: the feed's followers,
// everyone for a pod feed, and whoever they mention or answer. Never the
// author. Those mentioned or answered were told already when the pod has
// the twt from a copy of the feed at another address.
const fanOut = `INSERT OR IGNORE INTO unread (user_id, twt_id)
	SELECT x.user_id, x.twt_id FROM (
		SELECT s.user_id, t.id AS twt_id FROM twts t JOIN subscriptions s ON s.feed_id = t.feed_id AND s.kind = 'follow'
			WHERE NOT :first AND t.id IN (SELECT value FROM json_each(:ids))
		UNION ALL
		SELECT u.id, t.id FROM twts t JOIN feeds f ON f.id = t.feed_id JOIN users u
			WHERE NOT :first AND f.local_user_id IS NOT NULL AND t.id IN (SELECT value FROM json_each(:ids))
		UNION ALL
		SELECT own.local_user_id, t.id FROM mentions m JOIN feeds own ON own.norm = m.norm JOIN twts t ON t.id = m.twt_id
			WHERE own.local_user_id IS NOT NULL AND m.twt_id IN (SELECT value FROM json_each(:ids)) AND (NOT :first OR t.created > :recent)
				AND NOT EXISTS (SELECT 1 FROM twts o WHERE o.hash = t.hash AND o.id != t.id AND o.held = 0)
		UNION ALL
		SELECT own.local_user_id, t.id FROM twts t JOIN twts p ON p.hash = t.parent JOIN feeds own ON own.id = p.feed_id
			WHERE t.parent != '' AND own.local_user_id IS NOT NULL AND t.id IN (SELECT value FROM json_each(:ids)) AND (NOT :first OR t.created > :recent)
				AND NOT EXISTS (SELECT 1 FROM twts o WHERE o.hash = t.hash AND o.id != t.id AND o.held = 0)
	) x JOIN twts t ON t.id = x.twt_id JOIN feeds f ON f.id = t.feed_id
	WHERE x.user_id IS NOT f.local_user_id`

// Applied is what applying a fetch changed.
type Applied struct {
	New  []Twt    // twts the pod hadn't seen, or held twts now released
	Gone []string // the hashes of twts no longer in the feed
	// Followed are the people here whose followers changed with the feed's
	// "# follow" lines.
	Followed []int64
}

// ApplyFeed stores a fetched feed: its metadata and follows, the twts the
// pod hasn't seen, and which earlier ones are gone from it.
func (s *Store) ApplyFeed(ctx context.Context, feedID int64, meta FeedMeta, twts []NewTwt, f Fetched) (Applied, error) {
	var out Applied
	links, _ := json.Marshal(meta.Links)
	if meta.Links == nil {
		links = []byte("[]")
	}
	err := s.tx(ctx, func(tx *sql.Tx) error {
		// Whoever calls the feed by its own nick goes on doing so when it
		// takes another: that was never a name of theirs.
		if nick := truncate(meta.Nick, 64); nick != "" {
			if _, err := tx.ExecContext(ctx, `UPDATE subscriptions SET nick = '' WHERE feed_id = ?1 AND kind = 'follow' AND nick != ''
				AND nick = (SELECT nick FROM feeds WHERE id = ?1 AND nick != ?2)`, feedID, nick); err != nil {
				return err
			}
		}
		// A new "# prev" is a feed that rotated: its archive chain starts
		// over, at the file just made.
		res, err := tx.ExecContext(ctx, `UPDATE feeds SET hash_url = ?, nick = ?, description = ?, avatar = ?, kind = ?, links = ?, following = ?,
			archive_next = CASE WHEN prev = ? THEN archive_next ELSE '' END,
			prev = ?, refresh = ?, etag = ?, last_modified = ?, last_fetch = ?, next_fetch = ?, failures = 0, status = 'ok', error = '', redirect = ?
			WHERE id = ?`, meta.HashURL, truncate(meta.Nick, 64), truncate(meta.Description, 500), meta.Avatar, truncate(meta.Kind, 32), string(links),
			meta.Following, meta.Prev, meta.Prev, meta.Refresh, f.ETag, f.LastModified, ms(f.At), ms(f.Next), f.Redirect, feedID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound // merged into a copy of it while it was fetched
		}
		named, err := namedPeople(ctx, tx, feedID)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM feed_follows WHERE feed_id = ?", feedID); err != nil {
			return err
		}
		for _, fl := range meta.Follows {
			if _, err := tx.ExecContext(ctx, "INSERT INTO feed_follows (feed_id, nick, url, norm) VALUES (?, ?, ?, ?) ON CONFLICT DO NOTHING",
				feedID, truncate(fl.Nick, 64), fl.URL, fl.Norm); err != nil {
				return err
			}
		}
		if out.Followed, err = followLines(ctx, tx, feedID, named, f.At); err != nil {
			return err
		}

		type have struct {
			id            int64
			present, held bool
		}
		known := map[string]have{}
		rows, err := tx.QueryContext(ctx, "SELECT id, hash, present, held FROM twts WHERE feed_id = ? AND archived = 0", feedID)
		if err != nil {
			return err
		}
		for rows.Next() {
			var h have
			var hash string
			if err := rows.Scan(&h.id, &hash, &h.present, &h.held); err != nil {
				rows.Close()
				return err
			}
			known[hash] = h
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}

		// Oldest first, so a reply finds the twt it answers when both are new.
		sort.SliceStable(twts, func(i, j int) bool { return twts[i].Created.Before(twts[j].Created) })
		seen := map[string]bool{}
		now := ms(f.At)
		for _, t := range twts {
			if seen[t.Hash] {
				continue
			}
			seen[t.Hash] = true
			if h, ok := known[t.Hash]; ok {
				if h.held {
					// Released: in the file now, and news from here on.
					rt, err := scanTwt(tx.QueryRowContext(ctx, "UPDATE twts SET held = 0, present = 1, first_seen = ? WHERE id = ? RETURNING "+twtReturning, now, h.id))
					if err != nil {
						return err
					}
					out.New = append(out.New, rt)
				} else if !h.present {
					if _, err := bringBack(ctx, tx, feedID, t, false); err != nil {
						return err
					}
				}
				continue
			}
			root, err := rootOf(ctx, tx, t.Hash, t.Parent)
			if err != nil {
				return err
			}
			res, err := tx.ExecContext(ctx, `INSERT INTO twts (feed_id, hash, hash_version, created, ts_raw, text, parent, root, first_seen)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (feed_id, hash) DO NOTHING`, feedID, t.Hash, t.Version, ms(t.Created), t.TsRaw, t.Text, t.Parent, root, now)
			if err != nil {
				return err
			}
			if k, _ := res.RowsAffected(); k == 0 {
				// Archived here, and back in the feed itself.
				if _, err := tx.ExecContext(ctx, "UPDATE twts SET archived = 0, present = 1 WHERE feed_id = ? AND hash = ?", feedID, t.Hash); err != nil {
					return err
				}
				continue
			}
			id, _ := res.LastInsertId()
			// Twts that answered this one before the pod knew it started
			// their conversation here; it now starts where this one does.
			if root != t.Hash {
				if _, err := tx.ExecContext(ctx, "UPDATE twts SET root = ? WHERE root = ? AND id != ?", root, t.Hash, id); err != nil {
					return err
				}
			}
			if err := insertMentions(ctx, tx, id, t.Mentions); err != nil {
				return err
			}
			out.New = append(out.New, Twt{ID: id, FeedID: feedID, Hash: t.Hash, HashVersion: t.Version, Created: ms(t.Created),
				TsRaw: t.TsRaw, Text: t.Text, Parent: t.Parent, Root: root, Present: true, FirstSeen: now})
		}
		for hash, h := range known {
			// Held twts aren't in the file until they're released.
			if !seen[hash] && h.present && !h.held {
				if err := forget(ctx, tx, h.id); err != nil {
					return err
				}
				out.Gone = append(out.Gone, hash)
			}
		}
		if len(out.New) == 0 {
			return nil
		}
		ids := make([]int64, len(out.New))
		for i, t := range out.New {
			ids[i] = t.ID
		}
		b, _ := json.Marshal(ids)
		_, err = tx.ExecContext(ctx, fanOut, sql.Named("ids", string(b)), sql.Named("first", f.First),
			sql.Named("recent", ms(f.At.Add(-HistoryUnread))))
		return err
	})
	return out, err
}

// forget erases what a twt said, as it's gone from its feed: deleted,
// edited or rotated out. Its hash and its place in the conversation stay,
// for the twts that answer it, and so do people's marks on it: should it
// come back, it's no news.
func forget(ctx context.Context, tx *sql.Tx, id int64) error {
	if _, err := tx.ExecContext(ctx, "UPDATE twts SET present = 0, text = '' WHERE id = ?", id); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "DELETE FROM mentions WHERE twt_id = ?", id)
	return err
}

// bringBack restores a twt forgotten, now that its feed, or an archive of
// it, has it. It reports whether the twt was one.
func bringBack(ctx context.Context, tx *sql.Tx, feedID int64, t NewTwt, archived bool) (bool, error) {
	var id int64
	err := tx.QueryRowContext(ctx, "UPDATE twts SET present = 1, archived = ?, text = ? WHERE feed_id = ? AND hash = ? AND present = 0 RETURNING id",
		archived, t.Text, feedID, t.Hash).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, insertMentions(ctx, tx, id, t.Mentions)
}

// rootOf is where the conversation a twt answers starts: its parent's
// root, or the parent itself when the pod hasn't seen it.
func rootOf(ctx context.Context, tx *sql.Tx, hash, parent string) (string, error) {
	if parent == "" || parent == hash {
		return hash, nil
	}
	var r string
	switch err := tx.QueryRowContext(ctx, "SELECT root FROM twts WHERE hash = ? ORDER BY id LIMIT 1", parent).Scan(&r); {
	case err == nil:
		return r, nil
	case errors.Is(err, sql.ErrNoRows):
		return parent, nil
	default:
		return "", err
	}
}

// Copies.

// Copies are the other feeds the pod knows that hold exactly the twts
// this one holds, hash for hash: the same feed at another address, as one
// that redirects to it. Only the twts in the file count, not archives or
// twts gone from it. Feeds that share only some, as a mirror left behind
// or a feed that copied another's "# url", aren't copies.
func (s *Store) Copies(ctx context.Context, feedID int64) ([]Feed, error) {
	rows, err := s.r.QueryContext(ctx, `WITH mine AS (SELECT m.hash FROM twts m WHERE m.feed_id = :id AND m.present = 1 AND m.archived = 0 AND m.held = 0)
		SELECT `+feedCols+` FROM feeds f WHERE f.id IN (
			SELECT o.feed_id FROM mine JOIN twts o ON o.hash = mine.hash
			WHERE o.feed_id != :id AND o.present = 1 AND o.archived = 0 AND o.held = 0
			GROUP BY o.feed_id HAVING count(*) = (SELECT count(*) FROM mine))
		AND (SELECT count(*) FROM twts c WHERE c.feed_id = f.id AND c.present = 1 AND c.archived = 0 AND c.held = 0) = (SELECT count(*) FROM mine)
		ORDER BY f.id`, sql.Named("id", feedID))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Feed
	for rows.Next() {
		f, err := scanFeed(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// Merged is someone who followed a feed merged into a copy of it.
type Merged struct {
	UserID int64
	Nick   string // what they called the feed
	// Had: they followed the copy too, or it's their own.
	Had bool
}

// MergeFeed merges a feed the pod fetches into a copy of it, which stays:
// its followers follow the copy, its twts become the copy's with their
// read marks and bookmarks, and its address is another of the copy's, so
// following or mentioning it reaches the copy from now on. It returns who
// followed it; no one when either feed is gone.
func (s *Store) MergeFeed(ctx context.Context, from, into int64) ([]Merged, error) {
	var out []Merged
	err := s.tx(ctx, func(tx *sql.Tx) error {
		var url, norm, intoNorm string
		var local sql.NullInt64
		err := tx.QueryRowContext(ctx, "SELECT f.url, f.norm, f.local_user_id, k.norm FROM feeds f JOIN feeds k ON k.id = ?2 WHERE f.id = ?1 AND f.id != k.id",
			from, into).Scan(&url, &norm, &local, &intoNorm)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			return nil
		case err != nil:
			return err
		case local.Valid:
			return errors.New("store: a feed someone here has can't merge into another")
		}
		if out, err = mergedFollowers(ctx, tx, from, into); err != nil {
			return err
		}
		if err := merge(ctx, tx, into, from); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO feed_aliases (norm, url, feed_id) VALUES (?, ?, ?) ON CONFLICT (norm) DO NOTHING", norm, url, into); err != nil {
			return err
		}
		return moveMentions(ctx, tx, norm, intoNorm)
	})
	return out, err
}

// mergedFollowers are the people here who follow a feed that's to become
// another.
func mergedFollowers(ctx context.Context, tx *sql.Tx, from, into int64) ([]Merged, error) {
	rows, err := tx.QueryContext(ctx, `SELECT s.user_id, s.nick, EXISTS (SELECT 1 FROM subscriptions k WHERE k.user_id = s.user_id AND k.feed_id = ?2)
		FROM subscriptions s WHERE s.feed_id = ?1 AND s.kind = 'follow' ORDER BY s.user_id`, from, into)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Merged
	for rows.Next() {
		var m Merged
		if err := rows.Scan(&m.UserID, &m.Nick, &m.Had); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// MoveFeed has the pod fetch a feed at another of its addresses, one it
// has from a copy merged into it; the address it leaves still reaches it.
// It returns the feed's followers here, whose feed files name the old
// one, and ErrNotFound when that address isn't the feed's.
func (s *Store) MoveFeed(ctx context.Context, feedID int64, norm string) ([]Merged, error) {
	var out []Merged
	err := s.tx(ctx, func(tx *sql.Tx) error {
		var url, oldURL, oldNorm string
		err := tx.QueryRowContext(ctx, `SELECT a.url, f.url, f.norm FROM feed_aliases a JOIN feeds f ON f.id = a.feed_id
			WHERE a.norm = ? AND f.id = ? AND f.local_user_id IS NULL`, norm, feedID).Scan(&url, &oldURL, &oldNorm)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if out, err = mergedFollowers(ctx, tx, feedID, 0); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM feed_aliases WHERE norm = ?", norm); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE feeds SET url = ?, norm = ?, redirect = '' WHERE id = ?", url, norm, feedID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO feed_aliases (norm, url, feed_id) VALUES (?, ?, ?)", oldNorm, oldURL, feedID); err != nil {
			return err
		}
		if err := moveFollower(ctx, tx, oldNorm, feedID); err != nil {
			return err
		}
		return moveMentions(ctx, tx, oldNorm, norm)
	})
	return out, err
}

// AliasNorms maps every feed's other addresses, normalized, to the feed.
func (s *Store) AliasNorms(ctx context.Context) (map[string]int64, error) {
	rows, err := s.r.QueryContext(ctx, "SELECT norm, feed_id FROM feed_aliases")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var norm string
		var id int64
		if err := rows.Scan(&norm, &id); err != nil {
			return nil, err
		}
		out[norm] = id
	}
	return out, rows.Err()
}

// Subscriptions.

// Subscribe makes a user follow a feed, or renames it for them if they do
// and nick isn't empty. The feed's backlog arrives read: what the pod
// fetches from now on is news.
func (s *Store) Subscribe(ctx context.Context, userID, feedID int64, nick string, now time.Time) error {
	_, err := s.w.ExecContext(ctx, `INSERT INTO subscriptions (user_id, feed_id, kind, nick, created_at) VALUES (?, ?, 'follow', ?, ?)
		ON CONFLICT DO UPDATE SET nick = excluded.nick WHERE kind = 'follow' AND excluded.nick != ''`, userID, feedID, truncate(nick, 64), ms(now))
	return err
}

// RenameFollow changes what a user calls a feed they follow; "" is the
// feed's own nick. It returns ErrNotFound when they don't follow it.
func (s *Store) RenameFollow(ctx context.Context, userID, feedID int64, nick string) error {
	res, err := s.w.ExecContext(ctx, "UPDATE subscriptions SET nick = ? WHERE user_id = ? AND feed_id = ? AND kind = 'follow'", truncate(nick, 64), userID, feedID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// Unsubscribe stops a user following a feed. Its twts they hadn't read
// stop being news, but for those that mention or answer them, and a pod
// feed's, which they still see in the Pod view.
func (s *Store) Unsubscribe(ctx context.Context, userID, feedID int64) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM subscriptions WHERE user_id = ? AND feed_id = ? AND kind = 'follow'", userID, feedID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM unread WHERE user_id = ?1
			AND (SELECT feed_id FROM twts WHERE id = twt_id) = ?2
			AND NOT EXISTS (SELECT 1 FROM feeds WHERE id = ?2 AND local_user_id IS NOT NULL)
			AND twt_id NOT IN (SELECT m.twt_id FROM mentions m JOIN feeds own ON own.norm = m.norm WHERE own.local_user_id = ?1)
			AND twt_id NOT IN (SELECT t.id FROM twts t JOIN twts p ON p.hash = t.parent JOIN feeds own ON own.id = p.feed_id
				WHERE t.feed_id = ?2 AND t.parent != '' AND own.local_user_id = ?1)`, userID, feedID)
		return err
	})
}

// Sub is how a user follows a feed.
type Sub struct {
	Kind string // own | follow
	Nick string // what they call it, "" for its own nick
}

// Subscriptions maps the feeds a user follows to how.
func (s *Store) Subscriptions(ctx context.Context, userID int64) (map[int64]Sub, error) {
	rows, err := s.r.QueryContext(ctx, "SELECT feed_id, kind, nick FROM subscriptions WHERE user_id = ?", userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]Sub{}
	for rows.Next() {
		var id int64
		var sub Sub
		if err := rows.Scan(&id, &sub.Kind, &sub.Nick); err != nil {
			return nil, err
		}
		out[id] = sub
	}
	return out, rows.Err()
}

// Subscribers lists the users who follow a feed, or whose feed it is.
func (s *Store) Subscribers(ctx context.Context, feedID int64) ([]int64, error) {
	return s.ids(ctx, "SELECT user_id FROM subscriptions WHERE feed_id = ?", feedID)
}

// Muters are the users who muted a feed.
func (s *Store) Muters(ctx context.Context, feedID int64) (map[int64]bool, error) {
	ids, err := s.ids(ctx, "SELECT user_id FROM mutes WHERE feed_id = ?", feedID)
	out := map[int64]bool{}
	for _, id := range ids {
		out[id] = true
	}
	return out, err
}

// UnreadBy lists the users who hadn't read some of a feed's twts, gone
// from it or not: those whose counts change when these go.
func (s *Store) UnreadBy(ctx context.Context, feedID int64, hashes []string) ([]int64, error) {
	b, _ := json.Marshal(hashes)
	return s.ids(ctx, `SELECT u.id FROM users u WHERE EXISTS (SELECT 1 FROM twts t JOIN unread x ON x.user_id = u.id AND x.twt_id = t.id
		WHERE t.feed_id = ? AND t.hash IN (SELECT value FROM json_each(?)))`, feedID, string(b))
}

// MentionedUsers lists the users whose feeds have one of these normalized
// URLs.
func (s *Store) MentionedUsers(ctx context.Context, norms []string) ([]int64, error) {
	b, _ := json.Marshal(norms)
	return s.ids(ctx, `SELECT local_user_id FROM feeds WHERE local_user_id IS NOT NULL AND norm IN (SELECT value FROM json_each(?1))
		UNION SELECT f.local_user_id FROM feed_aliases a JOIN feeds f ON f.id = a.feed_id
			WHERE f.local_user_id IS NOT NULL AND a.norm IN (SELECT value FROM json_each(?1))`, string(b))
}

func (s *Store) ids(ctx context.Context, q string, args ...any) ([]int64, error) {
	rows, err := s.r.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// PublicFollowers returns the nicks and feed URLs of the pod users who
// follow a feed and let it be known.
func (s *Store) PublicFollowers(ctx context.Context, feedID int64) (map[string]string, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT u.nick, own.url FROM subscriptions s JOIN users u ON u.id = s.user_id
		JOIN feeds own ON own.local_user_id = u.id
		WHERE s.feed_id = ? AND s.kind = 'follow' AND u.follows_public = 1 AND u.disabled_at IS NULL ORDER BY u.nick`, feedID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var nick, url string
		if err := rows.Scan(&nick, &url); err != nil {
			return nil, err
		}
		out[nick] = url
	}
	return out, rows.Err()
}

// Who follows: the tokens of the multi-follower User-Agent.

// WhoFollowsTTL is how long a token answers; a feed gets a new one every
// WhoFollowsRotate.
const (
	WhoFollowsTTL    = 24 * time.Hour
	WhoFollowsRotate = time.Hour
)

// WhoFollowsToken returns the token to send to a feed now.
func (s *Store) WhoFollowsToken(ctx context.Context, feedID int64, now time.Time) (string, error) {
	var token string
	err := s.w.QueryRowContext(ctx, "SELECT token FROM who_follows WHERE feed_id = ? AND created_at > ? ORDER BY created_at DESC LIMIT 1",
		feedID, ms(now.Add(-WhoFollowsRotate))).Scan(&token)
	if err == nil {
		return token, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	token = base64.RawURLEncoding.EncodeToString(b)
	_, err = s.w.ExecContext(ctx, "INSERT INTO who_follows (token, feed_id, created_at) VALUES (?, ?, ?)", token, feedID, ms(now))
	return token, err
}

// WhoFollowsFeed is the feed a token was sent to, while it answers.
func (s *Store) WhoFollowsFeed(ctx context.Context, token string, now time.Time) (int64, error) {
	var id int64
	err := s.r.QueryRowContext(ctx, "SELECT feed_id FROM who_follows WHERE token = ? AND created_at > ?", token, ms(now.Add(-WhoFollowsTTL))).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	return id, err
}

// PruneWhoFollows forgets tokens that no longer answer.
func (s *Store) PruneWhoFollows(ctx context.Context, now time.Time) error {
	_, err := s.w.ExecContext(ctx, "DELETE FROM who_follows WHERE created_at <= ?", ms(now.Add(-WhoFollowsTTL)))
	return err
}

// Pins keeps Gemini certificate pins in the database (fetch.PinStore).
type Pins struct{ S *Store }

func (p Pins) Pin(server string) (string, time.Time, bool) {
	var fp string
	var na int64
	if err := p.S.r.QueryRow("SELECT fingerprint, not_after FROM tls_pins WHERE server = ?", server).Scan(&fp, &na); err != nil {
		return "", time.Time{}, false
	}
	return fp, time.UnixMilli(na), true
}

func (p Pins) TrustPin(server, fingerprint string, notAfter time.Time) error {
	_, err := p.S.w.Exec(`INSERT INTO tls_pins (server, fingerprint, not_after, trusted_at) VALUES (?, ?, ?, ?)
		ON CONFLICT DO UPDATE SET fingerprint = excluded.fingerprint, not_after = excluded.not_after, pending = '', pending_not_after = 0,
			trusted_at = CASE WHEN fingerprint = excluded.fingerprint THEN trusted_at ELSE excluded.trusted_at END`,
		server, fingerprint, ms(notAfter), ms(time.Now()))
	return err
}

func (p Pins) ChangedPin(server, fingerprint string, notAfter time.Time) error {
	_, err := p.S.w.Exec("UPDATE tls_pins SET pending = ?, pending_not_after = ? WHERE server = ?", fingerprint, ms(notAfter), server)
	return err
}
