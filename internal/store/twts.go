package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Twt is a twt as stored. One not Present is gone from its feed, and its
// Text with it.
type Twt struct {
	ID, FeedID        int64
	Hash              string
	HashVersion       int
	Created           int64
	TsRaw, Text       string
	Parent, Root      string
	Present, Archived bool
	FirstSeen         int64
	// Held twts wait for their author's hold to end; only they see them.
	Held bool
}

const twtCols = "t.id, t.feed_id, t.hash, t.hash_version, t.created, t.ts_raw, t.text, t.parent, t.root, t.present, t.archived, t.first_seen, t.held"

// twtReturning is twtCols for a RETURNING clause, which can't name the
// table.
var twtReturning = strings.ReplaceAll(twtCols, "t.", "")

func scanTwt(row scanner, extra ...any) (Twt, error) {
	var t Twt
	err := row.Scan(append([]any{&t.ID, &t.FeedID, &t.Hash, &t.HashVersion, &t.Created, &t.TsRaw, &t.Text, &t.Parent, &t.Root,
		&t.Present, &t.Archived, &t.FirstSeen, &t.Held}, extra...)...)
	if errors.Is(err, sql.ErrNoRows) {
		return t, ErrNotFound
	}
	return t, err
}

func (s *Store) twts(ctx context.Context, q string, args ...any) ([]Twt, error) {
	rows, err := s.r.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Twt
	for rows.Next() {
		t, err := scanTwt(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// Cursor is a place in a list ordered newest first: the time and id (or
// root hash, for conversations) of the last item on the page before.
type Cursor struct {
	At  int64
	Key string
}

// ParseCursor reads "at:key"; an empty string is the start.
func ParseCursor(s string) (Cursor, error) {
	if s == "" {
		return Cursor{}, nil
	}
	at, key, ok := strings.Cut(s, ":")
	n, err := strconv.ParseInt(at, 10, 64)
	if !ok || err != nil || key == "" {
		return Cursor{}, fmt.Errorf("bad cursor %q", s)
	}
	return Cursor{At: n, Key: key}, nil
}

func (c Cursor) String() string { return strconv.FormatInt(c.At, 10) + ":" + c.Key }

// mentionIDs are the twts that mention user :u or answer their twts.
const mentionIDs = `SELECT m.twt_id AS id FROM mentions m JOIN feeds own ON own.norm = m.norm WHERE own.local_user_id = :u
	UNION SELECT r.id FROM feeds own JOIN twts o ON o.feed_id = own.id JOIN twts r ON r.parent = o.hash
		WHERE own.local_user_id = :u AND r.parent != ''`

// followedIDs are the feeds in user :u's timeline.
const followedIDs = `SELECT feed_id FROM subscriptions WHERE user_id = :u AND kind IN ('own', 'follow')`

// List selects a page of twts, newest first.
type List struct {
	// UserID is the viewer's; 0 is anyone, signed out, whose pod list
	// is the pod's open accounts and the conversations they take part in.
	UserID int64
	// View is timeline, unread, mentions, pod, bookmarks, feed or search.
	View   string
	FeedID int64  // feed
	Text   string // search: words the text contains
	From   string // search: the author's nick
	// Tags are the #tags (search.Tag keys) a twt must carry, Since and
	// Until (Unix ms, 0 for open) when it was posted: search.
	Tags         []string
	Since, Until int64
	HideBots     bool
	// Archived lists a feed's archived twts instead of its current ones (feed).
	Archived bool
	Before   Cursor
	Limit    int
}

// where is what every list leaves out: twts gone from their feed, muted
// feeds and conversations and, if the user asks, bots. Archived twts are
// out of the lists that follow what's new, but stay where people look for
// a twt they know of: mentions, bookmarks and search.
func (l List) where() (string, []any) { return l.whereAs("t", "f") }

// whereAs is where, for the twts and feeds tables named t and f.
func (l List) whereAs(t, f string) (string, []any) {
	w := []string{"{t}.present = 1", "({t}.held = 0 OR {f}.local_user_id IS :u)"}
	switch {
	case l.View == "feed" && l.Archived:
		w = append(w, "{t}.archived = 1")
	case l.View == "mentions" || l.View == "bookmarks" || l.View == "search":
	case l.View == "unread": // as each of the lists it draws from, below
	default:
		w = append(w, "{t}.archived = 0")
	}
	args := []any{sql.Named("u", l.UserID)}
	if l.View != "feed" {
		w = append(w, "NOT EXISTS (SELECT 1 FROM mutes m WHERE m.user_id = :u AND m.feed_id = {t}.feed_id)")
	}
	switch l.View {
	case "timeline", "unread", "mentions", "pod":
		w = append(w, "NOT EXISTS (SELECT 1 FROM thread_mutes tm WHERE tm.user_id = :u AND tm.root = {t}.root)")
	}
	if l.HideBots && l.View != "feed" {
		w = append(w, "{f}.kind NOT IN ('bot', 'rss')")
	}
	switch l.View {
	case "timeline":
		w = append(w, "{t}.feed_id IN ("+followedIDs+")")
	case "unread":
		// What the timeline, the mentions and the pod's list count as
		// unread, and nothing else: each count has its twts here, however
		// far down its own list they are.
		w = append(w, "{f}.local_user_id IS NOT :u", "{t}.id IN (SELECT twt_id FROM unread WHERE user_id = :u)",
			"({t}.archived = 0 AND ({f}.local_user_id IS NOT NULL OR {t}.feed_id IN ("+followedIDs+")) OR {t}.id IN ("+mentionIDs+"))")
	case "mentions":
		w = append(w, "{f}.local_user_id IS NOT :u AND {t}.id IN ("+mentionIDs+")")
	case "pod":
		if l.UserID == 0 {
			// Readers: the conversations the people here take part in,
			// whoever writes in them, but for a disabled account. Their
			// own twts are in those too. Starting from the conversations
			// lets the root index find the twts, not a scan of them all.
			w = append(w, `{t}.root IN (SELECT p.root FROM twts p JOIN feeds pf ON pf.id = p.feed_id
				JOIN users pu ON pu.id = pf.local_user_id WHERE p.present = 1 AND p.held = 0 AND pu.disabled_at IS NULL)`,
				"({f}.local_user_id IS NULL OR {f}.local_user_id IN (SELECT id FROM users WHERE disabled_at IS NULL))")
		} else {
			w = append(w, "{f}.local_user_id IS NOT NULL")
		}
	case "bookmarks":
		w = append(w, "{t}.id IN (SELECT twt_id FROM bookmarks WHERE user_id = :u)")
	case "feed":
		w = append(w, "{t}.feed_id = :feed")
		args = append(args, sql.Named("feed", l.FeedID))
	case "search":
		if q := ftsQuery(l.Text); q != "" {
			w = append(w, "{t}.id IN (SELECT rowid FROM twts_fts WHERE twts_fts MATCH :text)")
			args = append(args, sql.Named("text", q))
		} else if l.Text != "" {
			w = append(w, "0") // nothing but punctuation: no words to find
		}
		if l.From != "" {
			// By its own nick, or what the user calls it.
			w = append(w, `(lower({f}.nick) = lower(:from) OR {f}.id IN (SELECT feed_id FROM subscriptions
				WHERE user_id = :u AND kind = 'follow' AND lower(nick) = lower(:from)))`)
			args = append(args, sql.Named("from", l.From))
		}
		for i, tag := range l.Tags {
			name := "tag" + strconv.Itoa(i)
			w = append(w, "{t}.id IN (SELECT twt_id FROM tags WHERE tag = :"+name+")")
			args = append(args, sql.Named(name, tag))
		}
		if l.Since != 0 {
			w = append(w, "{t}.created >= :since")
			args = append(args, sql.Named("since", l.Since))
		}
		if l.Until != 0 {
			w = append(w, "{t}.created < :until")
			args = append(args, sql.Named("until", l.Until))
		}
	}
	return strings.NewReplacer("{t}", t, "{f}", f).Replace(strings.Join(w, " AND ")), args
}

// Twts returns a page of a list and the cursor of the next, if any.
func (s *Store) Twts(ctx context.Context, l List) ([]Twt, string, error) {
	where, args := l.where()
	if l.Before.Key != "" {
		id, _ := strconv.ParseInt(l.Before.Key, 10, 64)
		where += " AND (t.created < :at OR (t.created = :at AND t.id < :id))"
		args = append(args, sql.Named("at", l.Before.At), sql.Named("id", id))
	}
	limit := l.Limit
	if limit <= 0 {
		limit = 30
	}
	args = append(args, sql.Named("n", limit+1))
	from := "twts t"
	switch l.View {
	case "mentions":
		// Start from the user's mentions, a few among everything.
		from = "(" + mentionIDs + ") x CROSS JOIN twts t ON t.id = x.id"
	case "unread":
		// And from what they haven't read, which may be years apart.
		from = "(SELECT twt_id AS id FROM unread WHERE user_id = :u) x CROSS JOIN twts t ON t.id = x.id"
	}
	out, err := s.twts(ctx, "SELECT "+twtCols+" FROM "+from+" JOIN feeds f ON f.id = t.feed_id WHERE "+where+
		" ORDER BY t.created DESC, t.id DESC LIMIT :n", args...)
	if err != nil || len(out) <= limit {
		return out, "", err
	}
	out = out[:limit]
	last := out[limit-1]
	return out, Cursor{At: last.Created, Key: strconv.FormatInt(last.ID, 10)}.String(), nil
}

// Count is how many twts a list has, those keep says yes to: all with a
// nil keep, which reads only their number.
func (s *Store) Count(ctx context.Context, l List, keep func(Twt) bool) (int, error) {
	where, args := l.where()
	from := "twts t JOIN feeds f ON f.id = t.feed_id WHERE " + where
	n := 0
	if keep == nil {
		err := s.r.QueryRowContext(ctx, "SELECT count(*) FROM "+from, args...).Scan(&n)
		return n, err
	}
	rows, err := s.r.QueryContext(ctx, "SELECT t.feed_id, t.text FROM "+from, args...)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var t Twt
		if err := rows.Scan(&t.FeedID, &t.Text); err != nil {
			return 0, err
		}
		if keep(t) {
			n++
		}
	}
	return n, rows.Err()
}

// Conversation is a conversation's place in the grouped timeline.
type Conversation struct {
	Root     string
	ActiveAt int64 // its latest twt's time
	Latest   int64 // and id
}

// Conversations returns a page of the conversations a list takes part
// in, the most recently active first: the user's timeline, or the pod's
// (View "pod"). It reads the list newest first, so the first twt of each
// conversation it meets is that conversation's latest, and stops once
// the page is full.
func (s *Store) Conversations(ctx context.Context, l List) ([]Conversation, string, error) {
	if l.View != "pod" {
		l.View = "timeline"
	}
	where, args := l.where()
	if l.Before.Key != "" {
		// Conversations on earlier pages are those active since the cursor.
		id, _ := strconv.ParseInt(l.Before.Key, 10, 64)
		later, _ := l.whereAs("t2", "f2")
		where += ` AND (t.created < :at OR (t.created = :at AND t.id < :id))
			AND NOT EXISTS (SELECT 1 FROM twts t2 JOIN feeds f2 ON f2.id = t2.feed_id WHERE t2.root = t.root AND ` + later + `
				AND (t2.created > :at OR (t2.created = :at AND t2.id >= :id)))`
		args = append(args, sql.Named("at", l.Before.At), sql.Named("id", id))
	}
	limit := l.Limit
	if limit <= 0 {
		limit = 30
	}
	// Without a LIMIT the planner would sort the whole timeline; reading
	// the time index newest first lets the scan stop early.
	rows, err := s.r.QueryContext(ctx, "SELECT t.root, t.created, t.id FROM twts t INDEXED BY twts_time JOIN feeds f ON f.id = t.feed_id WHERE "+where+
		" ORDER BY t.created DESC, t.id DESC", args...)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	var out []Conversation
	seen := map[string]bool{}
	for len(out) <= limit && rows.Next() {
		var c Conversation
		if err := rows.Scan(&c.Root, &c.ActiveAt, &c.Latest); err != nil {
			return nil, "", err
		}
		if !seen[c.Root] {
			seen[c.Root] = true
			out = append(out, c)
		}
	}
	if err := rows.Err(); err != nil || len(out) <= limit {
		return out, "", err
	}
	out = out[:limit]
	last := out[limit-1]
	return out, Cursor{At: last.ActiveAt, Key: strconv.FormatInt(last.Latest, 10)}.String(), nil
}

// TwtByHash returns the twt with a hash, preferring one still in its feed.
func (s *Store) TwtByHash(ctx context.Context, hash string) (Twt, error) {
	return scanTwt(s.r.QueryRowContext(ctx, "SELECT "+twtCols+" FROM twts t WHERE t.hash = ? ORDER BY t.present DESC, t.id LIMIT 1", hash))
}

// Thread returns the twts of a conversation: its root and everything that
// leads back to it, oldest first. Signed out (userID 0), a disabled
// account's twts aren't in it.
func (s *Store) Thread(ctx context.Context, root string, userID int64) ([]Twt, error) {
	return s.twts(ctx, "SELECT "+twtCols+` FROM twts t WHERE (t.root = :r OR t.hash = :r) AND t.present = 1
		AND (t.held = 0 OR t.feed_id IN (SELECT id FROM feeds WHERE local_user_id = :u))
		AND NOT EXISTS (SELECT 1 FROM mutes m WHERE m.user_id = :u AND m.feed_id = t.feed_id)
		AND (:u != 0 OR NOT EXISTS (SELECT 1 FROM feeds lf JOIN users lu ON lu.id = lf.local_user_id
			WHERE lf.id = t.feed_id AND lu.disabled_at IS NOT NULL))
		ORDER BY t.created, t.id`, sql.Named("r", root), sql.Named("u", userID))
}

// ReplyCounts counts the replies under each twt, all the way down.
func (s *Store) ReplyCounts(ctx context.Context, hashes []string) (map[string]int, error) {
	out := map[string]int{}
	if len(hashes) == 0 {
		return out, nil
	}
	b, _ := json.Marshal(hashes)
	rows, err := s.r.QueryContext(ctx, `WITH RECURSIVE d(top, h) AS (
			SELECT value, value FROM json_each(?)
			UNION SELECT d.top, t.hash FROM twts t JOIN d ON t.parent = d.h WHERE t.parent != '' AND t.present = 1 AND t.held = 0
		) SELECT top, count(*) - 1 FROM d GROUP BY top`, string(b))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var h string
		var n int
		if err := rows.Scan(&h, &n); err != nil {
			return nil, err
		}
		out[h] = n
	}
	return out, rows.Err()
}

// Marks says which of some twts a user has read and kept.
type Marks struct {
	Read, Bookmarked map[int64]bool
}

// MarksOf returns the user's marks on some twts.
func (s *Store) MarksOf(ctx context.Context, userID int64, ids []int64) (Marks, error) {
	m := Marks{Read: map[int64]bool{}, Bookmarked: map[int64]bool{}}
	if len(ids) == 0 {
		return m, nil
	}
	b, _ := json.Marshal(ids)
	unread := map[int64]bool{}
	for table, dst := range map[string]map[int64]bool{"unread": unread, "bookmarks": m.Bookmarked} {
		rows, err := s.r.QueryContext(ctx, "SELECT twt_id FROM "+table+" WHERE user_id = ? AND twt_id IN (SELECT value FROM json_each(?))", userID, string(b))
		if err != nil {
			return m, err
		}
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return m, err
			}
			dst[id] = true
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return m, err
		}
	}
	for _, id := range ids {
		m.Read[id] = !unread[id]
	}
	return m, nil
}

// countCap bounds unread counts: past it, the client shows "999+".
const countCap = 1000

// Unread counts the twts in a list the user hasn't read, up to countCap.
// Their own twts are read.
func (s *Store) Unread(ctx context.Context, l List) (int, error) {
	where, args := l.where()
	args = append(args, sql.Named("cap", countCap))
	var n int
	err := s.r.QueryRowContext(ctx, `SELECT count(*) FROM (SELECT 1 FROM unread x JOIN twts t ON t.id = x.twt_id JOIN feeds f ON f.id = t.feed_id
		WHERE x.user_id = :u AND `+where+` AND f.local_user_id IS NOT :u LIMIT :cap)`, args...).Scan(&n)
	return n, err
}

// SetRead marks the twts with these hashes read or unread, and returns
// the hashes it changed.
func (s *Store) SetRead(ctx context.Context, userID int64, hashes []string, read bool) ([]string, error) {
	b, _ := json.Marshal(hashes)
	q := `DELETE FROM unread WHERE user_id = ?1 AND twt_id IN (SELECT id FROM twts WHERE hash IN (SELECT value FROM json_each(?2)))
		RETURNING (SELECT hash FROM twts WHERE id = twt_id)`
	if !read {
		q = `INSERT OR IGNORE INTO unread (user_id, twt_id) SELECT ?1, id FROM twts WHERE hash IN (SELECT value FROM json_each(?2))
			RETURNING (SELECT hash FROM twts WHERE id = twt_id)`
	}
	return s.strings(ctx, s.w, q, userID, string(b))
}

// MarkListRead marks every unread twt in a list read, and returns their
// hashes.
func (s *Store) MarkListRead(ctx context.Context, l List) ([]string, error) {
	where, args := l.where()
	return s.strings(ctx, s.w, `DELETE FROM unread WHERE user_id = :u AND twt_id IN (
		SELECT t.id FROM unread x JOIN twts t ON t.id = x.twt_id JOIN feeds f ON f.id = t.feed_id WHERE x.user_id = :u AND `+where+`)
		RETURNING (SELECT hash FROM twts WHERE id = twt_id)`, args...)
}

// markThreads marks read the unread twts of the conversations whose root
// is among roots, an SQL condition on t.root: all that Thread shows of
// them, whoever wrote it.
func (s *Store) markThreads(ctx context.Context, roots string, args ...any) ([]string, error) {
	return s.strings(ctx, s.w, `DELETE FROM unread WHERE user_id = :u AND twt_id IN (
		SELECT t.id FROM unread x JOIN twts t ON t.id = x.twt_id WHERE x.user_id = :u AND t.present = 1 AND t.held = 0
			AND NOT EXISTS (SELECT 1 FROM mutes m WHERE m.user_id = :u AND m.feed_id = t.feed_id) AND `+roots+`)
		RETURNING (SELECT hash FROM twts WHERE id = twt_id)`, args...)
}

// MarkThreadRead marks every unread twt of a conversation read, and
// returns their hashes.
func (s *Store) MarkThreadRead(ctx context.Context, userID int64, root string) ([]string, error) {
	return s.markThreads(ctx, "t.root = :r", sql.Named("u", userID), sql.Named("r", root))
}

// MarkConversationsRead marks every unread twt read in the conversations
// a list takes part in (see Conversations), and returns their hashes: the
// list's own, and those of people it leaves out.
func (s *Store) MarkConversationsRead(ctx context.Context, l List) ([]string, error) {
	where, args := l.whereAs("t2", "f2")
	return s.markThreads(ctx, "EXISTS (SELECT 1 FROM twts t2 JOIN feeds f2 ON f2.id = t2.feed_id WHERE t2.root = t.root AND "+where+")", args...)
}

func (s *Store) strings(ctx context.Context, db *sql.DB, q string, args ...any) ([]string, error) {
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// SetBookmark keeps or drops the twt with a hash.
func (s *Store) SetBookmark(ctx context.Context, userID int64, hash string, on bool, now time.Time) error {
	t, err := s.TwtByHash(ctx, hash)
	if err != nil {
		return err
	}
	if on {
		_, err = s.w.ExecContext(ctx, "INSERT OR IGNORE INTO bookmarks (user_id, twt_id, created_at) VALUES (?, ?, ?)", userID, t.ID, ms(now))
	} else {
		_, err = s.w.ExecContext(ctx, "DELETE FROM bookmarks WHERE user_id = ? AND twt_id IN (SELECT id FROM twts WHERE hash = ?)", userID, hash)
	}
	return err
}

// SetMute hides a feed from the user's lists, or shows it again.
func (s *Store) SetMute(ctx context.Context, userID, feedID int64, on bool) error {
	var err error
	if on {
		_, err = s.w.ExecContext(ctx, "INSERT OR IGNORE INTO mutes (user_id, feed_id) SELECT ?, id FROM feeds WHERE id = ?", userID, feedID)
	} else {
		_, err = s.w.ExecContext(ctx, "DELETE FROM mutes WHERE user_id = ? AND feed_id = ?", userID, feedID)
	}
	return err
}

// FeedStats are a feed's numbers, as one user sees them.
type FeedStats struct {
	Twts, Followers int
	FollowsYou      bool
}

// StatsOf counts a feed's twts, with the archived ones of a feed hosted
// here, all of which the pod has, and the followers the pod knows of: feeds
// whose "# follow" lines name it, and pod users who follow it. Those who
// keep their follows to themselves count, but aren't said to follow you.
func (s *Store) StatsOf(ctx context.Context, f Feed, userID int64) (FeedStats, error) {
	var st FeedStats
	err := s.r.QueryRowContext(ctx, `SELECT
		(SELECT count(*) FROM twts WHERE feed_id = :id AND present = 1 AND (archived = 0 OR :local != 0)),
		(SELECT count(*) FROM (SELECT feed_id FROM feed_follows WHERE norm = :norm OR norm IN (SELECT norm FROM feed_aliases WHERE feed_id = :id)
			UNION SELECT lf.id FROM subscriptions s JOIN feeds lf ON lf.local_user_id = s.user_id WHERE s.feed_id = :id AND s.kind = 'follow')),
		EXISTS (SELECT 1 FROM feed_follows ff WHERE ff.feed_id = :id AND ff.norm IN (SELECT norm FROM feeds WHERE local_user_id = :u
				UNION SELECT a.norm FROM feed_aliases a JOIN feeds own ON own.id = a.feed_id WHERE own.local_user_id = :u))
			OR EXISTS (SELECT 1 FROM subscriptions s WHERE s.feed_id = (SELECT id FROM feeds WHERE local_user_id = :u)
				AND s.user_id = :local AND s.kind = 'follow' AND (SELECT follows_public FROM users WHERE id = :local))`,
		sql.Named("id", f.ID), sql.Named("norm", f.Norm), sql.Named("u", userID), sql.Named("local", f.LocalUserID)).Scan(&st.Twts, &st.Followers, &st.FollowsYou)
	return st, err
}

// Followed is a feed a user follows, with what's new in it.
type Followed struct {
	Feed      Feed
	Nick      string // what the user called it when following
	Unread    int
	LastTwtAt int64
}

// Following lists the feeds a user follows.
func (s *Store) Following(ctx context.Context, userID int64) ([]Followed, error) {
	rows, err := s.r.QueryContext(ctx, "SELECT "+feedCols+`,
		COALESCE((SELECT max(created) FROM twts WHERE feed_id = f.id AND present = 1 AND archived = 0), 0),
		COALESCE(c.n, 0), s.nick
		FROM subscriptions s JOIN feeds f ON f.id = s.feed_id
		LEFT JOIN (SELECT t.feed_id, count(*) AS n FROM unread x JOIN twts t ON t.id = x.twt_id
			WHERE x.user_id = :u AND t.present = 1 AND t.archived = 0 GROUP BY t.feed_id) c ON c.feed_id = f.id
		WHERE s.user_id = :u AND s.kind = 'follow'`, sql.Named("u", userID))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Followed
	for rows.Next() {
		var fd Followed
		if fd.Feed, err = scanFeed(rows, &fd.LastTwtAt, &fd.Unread, &fd.Nick); err != nil {
			return nil, err
		}
		out = append(out, fd)
	}
	return out, rows.Err()
}

// Suggestion is a feed the feeds a user follows follow.
type Suggestion struct {
	Nick, URL, Norm string
	By              []int64 // the followed feeds that follow it
}

// Suggestions ranks the feeds the user's follows follow, and the user
// doesn't, by how many of them do.
func (s *Store) Suggestions(ctx context.Context, userID int64, limit int) ([]Suggestion, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT ff.norm, min(ff.url), min(ff.nick), group_concat(ff.feed_id) FROM feed_follows ff
		WHERE ff.feed_id IN (SELECT feed_id FROM subscriptions WHERE user_id = :u)
		AND ff.norm NOT IN (SELECT f.norm FROM subscriptions s JOIN feeds f ON f.id = s.feed_id WHERE s.user_id = :u
			UNION SELECT a.norm FROM subscriptions s JOIN feed_aliases a ON a.feed_id = s.feed_id WHERE s.user_id = :u)
		GROUP BY ff.norm ORDER BY count(*) DESC, min(ff.nick) LIMIT :n`, sql.Named("u", userID), sql.Named("n", limit))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Suggestion
	for rows.Next() {
		var sg Suggestion
		var by string
		if err := rows.Scan(&sg.Norm, &sg.URL, &sg.Nick, &by); err != nil {
			return nil, err
		}
		for _, v := range strings.Split(by, ",") {
			if id, err := strconv.ParseInt(v, 10, 64); err == nil {
				sg.By = append(sg.By, id)
			}
		}
		out = append(out, sg)
	}
	return out, rows.Err()
}

// LatestTwt is a feed's newest twt.
func (s *Store) LatestTwt(ctx context.Context, feedID int64) (Twt, error) {
	// Not one held: that's its author's alone until it goes out.
	return scanTwt(s.r.QueryRowContext(ctx, "SELECT "+twtCols+" FROM twts t WHERE t.feed_id = ? AND t.present = 1 AND t.archived = 0 AND t.held = 0 ORDER BY t.created DESC, t.id DESC LIMIT 1", feedID))
}
