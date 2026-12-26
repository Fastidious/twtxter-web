package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"
)

// Followers of the people here. Two things name them: the "# follow"
// lines of the feeds the pod reads (ApplyFeed), which confirm it, and
// requests for someone's feed (SawFollower, AddFollower), which anyone can
// make up.

const (
	// FollowerLasts is how long a follower only requests name stays one
	// without being named again, and how long a feed is gone before it
	// follows no one.
	FollowerLasts = 30 * 24 * time.Hour
	// UnlistedLasts is that for one whose feed lists others they follow,
	// but not the person: they don't hide it, so they stopped. Until then,
	// their feed may only have the person at an address the pod doesn't
	// know, which a client that still asks shows.
	UnlistedLasts = 24 * time.Hour
	// FollowerMemory is how long someone who left is remembered, so that
	// coming back isn't marked new.
	FollowerMemory = 365 * 24 * time.Hour
	// FollowersQuiet is how long the followers found after an upgrade, an
	// import or a new domain are taken for old ones.
	FollowersQuiet = 7 * 24 * time.Hour
	// MaxUnconfirmed is the most unconfirmed followers kept for a person:
	// made-up requests can't fill the pod.
	MaxUnconfirmed = 500
	// seenEvery is how often a follower's last_seen is written.
	seenEvery = time.Hour
)

// Follower is someone who follows a person here.
type Follower struct {
	Norm, URL, Nick string
	FeedID          int64 // their feed, when the pod has it; else 0
	Confirmed       bool  // their feed's "# follow" lines name the person's
	Since           int64 // when they were first seen following, or back after they left; 0 if before the pod kept track
	New             bool  // not shown in the list yet
}

// addressesOf are the normalized addresses of the feed of the user in x.
const addressesOf = `(SELECT own.norm FROM feeds own WHERE own.local_user_id = x.user_id
	UNION ALL SELECT a.norm FROM feeds own JOIN feed_aliases a ON a.feed_id = own.id WHERE own.local_user_id = x.user_id)`

// sinceBack is when a followers row's person was first seen following, once
// something names them again: now for one who had left, so that they're
// among the latest in the list. A feed that was gone and is back never
// stopped following.
const sinceBack = `CASE WHEN left_at != 0 AND lost_at = 0 THEN :now ELSE first_seen END`

// confirmedX is whether the followers row x is confirmed.
const confirmedX = `EXISTS (SELECT 1 FROM feeds ff_f JOIN feed_follows ff ON ff.feed_id = ff_f.id
	WHERE ff_f.norm = x.norm AND ff.norm IN ` + addressesOf + `)`

// Followers lists who follows a person, the new ones first, then the
// latest.
func (s *Store) Followers(ctx context.Context, userID int64) ([]Follower, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT x.norm, COALESCE(f.url, x.url), COALESCE(NULLIF(f.nick, ''), x.nick), COALESCE(f.id, 0),
			`+confirmedX+`, x.first_seen, x.seen_at = 0
		FROM followers x LEFT JOIN feeds f ON f.norm = x.norm
		WHERE x.user_id = ? AND x.left_at = 0
		ORDER BY x.seen_at = 0 DESC, x.first_seen DESC, lower(x.nick), x.norm`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Follower
	for rows.Next() {
		var f Follower
		if err := rows.Scan(&f.Norm, &f.URL, &f.Nick, &f.FeedID, &f.Confirmed, &f.Since, &f.New); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// PrivateFollowers counts the people here who follow a person and keep
// their follows to themselves.
func (s *Store) PrivateFollowers(ctx context.Context, userID int64) (int, error) {
	var n int
	err := s.r.QueryRowContext(ctx, `SELECT count(*) FROM subscriptions s JOIN feeds own ON own.id = s.feed_id JOIN users u ON u.id = s.user_id
		WHERE own.local_user_id = ? AND s.kind = 'follow' AND u.follows_public = 0`, userID).Scan(&n)
	return n, err
}

// FollowersSeen clears the new marks of a person's followers, once the
// list showed them.
func (s *Store) FollowersSeen(ctx context.Context, userID int64, at time.Time) error {
	_, err := s.w.ExecContext(ctx, "UPDATE followers SET seen_at = ? WHERE user_id = ? AND seen_at = 0", ms(at), userID)
	return err
}

// QuietFollowers takes the followers found from now until then for old
// ones, as after an import, which brings a feed with its readers.
func (s *Store) QuietFollowers(ctx context.Context, userID int64, until time.Time) error {
	return s.exec1(ctx, "UPDATE users SET followers_quiet_until = max(followers_quiet_until, ?) WHERE id = ?", ms(until), userID)
}

// SawFollower notes that a request for a person's feed named a follower.
// known is whether the pod had them; changed, whether they're back in the
// list. One whose feed is gone stays out of it.
func (s *Store) SawFollower(ctx context.Context, userID int64, norm string, at time.Time) (known, changed bool, err error) {
	var last, left, lost int64
	err = s.r.QueryRowContext(ctx, "SELECT last_seen, left_at, lost_at FROM followers WHERE user_id = ? AND norm = ?", userID, norm).Scan(&last, &left, &lost)
	if err == sql.ErrNoRows {
		return false, false, nil
	}
	if err != nil {
		return false, false, err
	}
	back := left != 0 && lost == 0
	if !back && ms(at)-last < seenEvery.Milliseconds() {
		return true, false, nil
	}
	_, err = s.w.ExecContext(ctx, "UPDATE followers SET last_seen = :now, first_seen = "+sinceBack+", left_at = CASE WHEN lost_at = 0 THEN 0 ELSE left_at END WHERE user_id = :u AND norm = :norm",
		sql.Named("now", ms(at)), sql.Named("u", userID), sql.Named("norm", norm))
	return true, back && err == nil, err
}

// AddFollower adds a follower a request named, whose feed was looked at
// just now, and tells whether it did: past MaxUnconfirmed, the pod takes
// no more of those. One it knows already is only seen again.
func (s *Store) AddFollower(ctx context.Context, userID int64, norm, url, nick string, confirmed bool, at time.Time) (bool, error) {
	res, err := s.w.ExecContext(ctx, `INSERT INTO followers (user_id, norm, url, nick, first_seen, last_seen, checked_at, seen_at, told_at)
		SELECT u.id, :norm, :url, :nick, CASE WHEN u.followers_quiet_until > :now THEN 0 ELSE :now END, :now, :now,
			CASE WHEN u.followers_quiet_until > :now THEN :now ELSE 0 END, CASE WHEN u.followers_quiet_until > :now THEN :now ELSE 0 END
		FROM users u WHERE u.id = :u AND (:confirmed OR (SELECT count(*) FROM followers x WHERE x.user_id = u.id AND x.left_at = 0 AND NOT `+confirmedX+`) < :max)
		ON CONFLICT (user_id, norm) DO UPDATE SET first_seen = `+sinceBack+`, last_seen = excluded.last_seen, checked_at = excluded.checked_at, lost_at = 0, left_at = 0`,
		sql.Named("u", userID), sql.Named("norm", norm), sql.Named("url", url), sql.Named("nick", truncate(nick, 64)),
		sql.Named("confirmed", confirmed), sql.Named("max", MaxUnconfirmed), sql.Named("now", ms(at)))
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// NamesFeedOf tells whether one of these normalized addresses is of the
// feed of a person here.
func (s *Store) NamesFeedOf(ctx context.Context, userID int64, follows []Follow) (bool, error) {
	norms := make([]string, len(follows))
	for i, f := range follows {
		norms[i] = f.Norm
	}
	b, _ := json.Marshal(norms)
	var ok bool
	err := s.r.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM (SELECT ? AS user_id) x WHERE EXISTS (SELECT 1 FROM json_each(?) j WHERE j.value IN "+addressesOf+"))",
		userID, string(b)).Scan(&ok)
	return ok, err
}

// SpeaksHere tells whether any of a feed's twts mentions someone here or
// answers a twt of theirs.
func (s *Store) SpeaksHere(ctx context.Context, twts []NewTwt) (bool, error) {
	var norms, parents []string
	for _, t := range twts {
		norms = append(norms, t.Mentions...)
		if t.Parent != "" {
			parents = append(parents, t.Parent)
		}
	}
	m, _ := json.Marshal(norms)
	a, _ := json.Marshal(parents)
	var ok bool
	err := s.r.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM json_each(?1) j CROSS JOIN feeds f ON f.norm = j.value WHERE f.local_user_id IS NOT NULL)
		OR EXISTS (SELECT 1 FROM json_each(?1) j CROSS JOIN feed_aliases a ON a.norm = j.value JOIN feeds f ON f.id = a.feed_id WHERE f.local_user_id IS NOT NULL)
		OR EXISTS (SELECT 1 FROM json_each(?2) j CROSS JOIN twts t ON t.hash = j.value JOIN feeds f ON f.id = t.feed_id WHERE f.local_user_id IS NOT NULL)`,
		string(m), string(a)).Scan(&ok)
	return ok, err
}

// What a look at a follower's feed found.
const (
	FeedRead   = "read"
	FeedLists  = "lists" // read, and it has "# follow" lines
	FeedGone   = "gone"
	FeedFailed = "failed" // for now: it says nothing about the follower
)

// FollowerChecked notes a look at a follower's feed and what it found. A
// feed the pod has was read for everyone here it may follow. It returns
// whom they turn out to have stopped following: people the feed doesn't
// list among those it does, and no request named them for lately.
func (s *Store) FollowerChecked(ctx context.Context, userID int64, norm, found string, at time.Time) ([]int64, error) {
	var left []int64
	err := s.tx(ctx, func(tx *sql.Tx) error {
		args := []any{sql.Named("now", ms(at)), sql.Named("found", found), sql.Named("u", userID), sql.Named("norm", norm), sql.Named("old", ms(at.Add(-UnlistedLasts)))}
		if _, err := tx.ExecContext(ctx, `UPDATE followers SET checked_at = :now,
			lost_at = CASE WHEN :found IN ('read', 'lists') THEN 0 WHEN :found = 'gone' AND lost_at = 0 THEN :now ELSE lost_at END
			WHERE norm = :norm AND (user_id = :u OR EXISTS (SELECT 1 FROM feeds WHERE norm = :norm))`, args...); err != nil {
			return err
		}
		if found != FeedLists {
			return nil
		}
		rows, err := tx.QueryContext(ctx, `UPDATE followers AS x SET left_at = :now
			WHERE norm = :norm AND (user_id = :u OR EXISTS (SELECT 1 FROM feeds WHERE norm = :norm))
			AND left_at = 0 AND last_seen < :old AND NOT `+confirmedX+` RETURNING user_id`, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				return err
			}
			left = append(left, id)
		}
		return rows.Err()
	})
	return left, err
}

// ListsFollows tells whether a feed has "# follow" lines.
func (s *Store) ListsFollows(ctx context.Context, feedID int64) (bool, error) {
	var ok bool
	err := s.r.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM feed_follows WHERE feed_id = ?)", feedID).Scan(&ok)
	return ok, err
}

// FollowerToCheck is a follower whose feed is due a look.
type FollowerToCheck struct {
	UserID          int64
	Norm, URL, Nick string
}

// FollowersToCheck lists followers to look at again, the longest ago
// first: the ones not looked at for every, and, once, the ones requests
// named until silent ago whose feed the pod has. The line that feed had
// may be gone; those only requests name have none to lose. A feed the pod
// has is listed once, however many here it follows: one look does for all.
func (s *Store) FollowersToCheck(ctx context.Context, now time.Time, every, silent time.Duration, limit int) ([]FollowerToCheck, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT x.user_id, x.norm, x.url, x.nick FROM followers x LEFT JOIN feeds f ON f.norm = x.norm
		WHERE x.left_at = 0 AND f.local_user_id IS NULL
		AND (x.checked_at < :now - :every
			OR f.id IS NOT NULL AND x.last_seen > 0 AND x.last_seen <= :now - :silent AND x.checked_at < x.last_seen + :silent)
		GROUP BY x.norm, CASE WHEN f.id IS NULL THEN x.user_id END
		ORDER BY min(x.checked_at) LIMIT :limit`, sql.Named("now", ms(now)), sql.Named("every", every.Milliseconds()),
		sql.Named("silent", silent.Milliseconds()), sql.Named("limit", limit))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []FollowerToCheck
	for rows.Next() {
		var c FollowerToCheck
		if err := rows.Scan(&c.UserID, &c.Norm, &c.URL, &c.Nick); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// SweepFollowers ends what time ends: followers no request named in a
// while and whose feed doesn't say so, feeds long gone, which follow no
// one any more, and the memory of those who left long ago. It also takes
// in, as old news, the followers the pod's feeds already named when a
// person took a new address. It returns whose followers changed.
func (s *Store) SweepFollowers(ctx context.Context, now time.Time) ([]int64, error) {
	changed := map[int64]bool{}
	err := s.tx(ctx, func(tx *sql.Tx) error {
		args := []any{sql.Named("now", ms(now)), sql.Named("old", ms(now.Add(-FollowerLasts))), sql.Named("forget", ms(now.Add(-FollowerMemory)))}
		ids := func(q string) error {
			rows, err := tx.QueryContext(ctx, q, args...)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var id int64
				if err := rows.Scan(&id); err != nil {
					return err
				}
				changed[id] = true
			}
			return rows.Err()
		}
		exec := func(q string) error {
			_, err := tx.ExecContext(ctx, q, args...)
			return err
		}
		// A feed the pod keeps is gone or back as its fetches say.
		if err := exec(`UPDATE followers SET lost_at = :now WHERE lost_at = 0 AND norm IN (SELECT norm FROM feeds WHERE status = 'gone')`); err != nil {
			return err
		}
		if err := exec(`UPDATE followers SET lost_at = 0 WHERE lost_at != 0 AND norm IN (SELECT norm FROM feeds WHERE status = 'ok')`); err != nil {
			return err
		}
		// Gone for long: it names no one, until it's fetched whole again.
		if err := exec(`DELETE FROM feed_follows WHERE feed_id IN (SELECT f.id FROM followers x JOIN feeds f ON f.norm = x.norm
			WHERE x.lost_at != 0 AND x.lost_at < :old AND f.status = 'gone')`); err != nil {
			return err
		}
		if err := exec(`UPDATE feeds SET etag = '', last_modified = '' WHERE status = 'gone' AND norm IN (SELECT norm FROM followers WHERE lost_at != 0 AND lost_at < :old)`); err != nil {
			return err
		}
		if err := ids(`INSERT INTO followers (user_id, norm, url, nick, first_seen, checked_at, seen_at, told_at)
			SELECT own.local_user_id, f.norm, f.url, f.nick, 0, f.last_fetch, :now, :now` + namedByFeeds + ` WHERE own.local_user_id IS NOT NULL AND own.id != f.id
			ON CONFLICT (user_id, norm) DO UPDATE SET left_at = 0 WHERE left_at != 0 RETURNING user_id`); err != nil {
			return err
		}
		if err := ids(`UPDATE followers AS x SET left_at = :now WHERE left_at = 0 AND ((lost_at != 0 AND lost_at < :old) OR (last_seen < :old AND NOT ` + confirmedX + `)) RETURNING user_id`); err != nil {
			return err
		}
		return exec("DELETE FROM followers WHERE left_at != 0 AND left_at < :forget")
	})
	out := make([]int64, 0, len(changed))
	for id := range changed {
		out = append(out, id)
	}
	return out, err
}

// namedByFeeds joins "# follow" lines (ff) to the feeds that have them (f)
// and the feeds they name, at any of their addresses (own).
const namedByFeeds = ` FROM feed_follows ff JOIN feeds f ON f.id = ff.feed_id
	JOIN feeds own ON own.id = COALESCE((SELECT o.id FROM feeds o WHERE o.norm = ff.norm), (SELECT a.feed_id FROM feed_aliases a WHERE a.norm = ff.norm))`

// namedPeople are the people here whose feeds a feed's "# follow" lines
// name.
func namedPeople(ctx context.Context, tx *sql.Tx, feedID int64) (map[int64]bool, error) {
	rows, err := tx.QueryContext(ctx, "SELECT own.local_user_id"+namedByFeeds+" WHERE ff.feed_id = ? AND own.local_user_id IS NOT NULL AND own.id != f.id", feedID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]bool{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

// followLines keeps the followers in step with a feed's "# follow" lines,
// which named the people in before, and returns whose followers changed.
// A line taken out is someone who stopped following, or hides it: a
// request that names them again brings them back.
func followLines(ctx context.Context, tx *sql.Tx, feedID int64, before map[int64]bool, at time.Time) ([]int64, error) {
	after, err := namedPeople(ctx, tx, feedID)
	if err != nil {
		return nil, err
	}
	var changed []int64
	for id := range after {
		var had bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM followers WHERE user_id = ? AND norm = (SELECT norm FROM feeds WHERE id = ?) AND left_at = 0)",
			id, feedID).Scan(&had); err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO followers (user_id, norm, url, nick, first_seen, checked_at, seen_at, told_at)
			SELECT u.id, f.norm, f.url, f.nick, CASE WHEN u.followers_quiet_until > :now THEN 0 ELSE :now END, :now,
				CASE WHEN u.followers_quiet_until > :now THEN :now ELSE 0 END, CASE WHEN u.followers_quiet_until > :now THEN :now ELSE 0 END
			FROM feeds f, users u WHERE f.id = :id AND u.id = :u
			ON CONFLICT (user_id, norm) DO UPDATE SET first_seen = `+sinceBack+`, url = excluded.url, nick = excluded.nick, checked_at = excluded.checked_at, lost_at = 0, left_at = 0`,
			sql.Named("now", ms(at)), sql.Named("id", feedID), sql.Named("u", id)); err != nil {
			return nil, err
		}
		if !had || !before[id] {
			changed = append(changed, id)
		}
	}
	for id := range before {
		if after[id] {
			continue
		}
		if _, err := tx.ExecContext(ctx, "UPDATE followers SET left_at = ? WHERE left_at = 0 AND user_id = ? AND norm = (SELECT norm FROM feeds WHERE id = ?)",
			ms(at), id, feedID); err != nil {
			return nil, err
		}
		changed = append(changed, id)
	}
	return changed, nil
}

// MoveFollower makes a follower known by an address the follower whose
// feed this is: the address leads to it.
func (s *Store) MoveFollower(ctx context.Context, from string, feedID int64) error {
	return s.tx(ctx, func(tx *sql.Tx) error { return moveFollower(ctx, tx, from, feedID) })
}

// moveFollower makes a follower known at one address known by a feed's
// main one, as when the two turn out to be one feed. No one follows
// themselves.
func moveFollower(ctx context.Context, tx *sql.Tx, from string, feedID int64) error {
	for _, q := range []string{
		"UPDATE OR IGNORE followers SET norm = (SELECT norm FROM feeds WHERE id = :id), url = (SELECT url FROM feeds WHERE id = :id) WHERE norm = :from",
		"DELETE FROM followers WHERE norm = :from AND :from != (SELECT norm FROM feeds WHERE id = :id)",
		"DELETE FROM followers WHERE norm = (SELECT norm FROM feeds WHERE id = :id) AND user_id = (SELECT local_user_id FROM feeds WHERE id = :id)",
	} {
		if _, err := tx.ExecContext(ctx, q, sql.Named("from", from), sql.Named("id", feedID)); err != nil {
			return err
		}
	}
	return nil
}
