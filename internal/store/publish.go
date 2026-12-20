package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// Held twts.

// InsertHeld stores a twt its author holds back: in their feed's twts, but
// seen by them alone, and not in the feed file until it's released.
func (s *Store) InsertHeld(ctx context.Context, feedID int64, t NewTwt, now time.Time) (Twt, error) {
	var out Twt
	err := s.tx(ctx, func(tx *sql.Tx) error {
		root, err := rootOf(ctx, tx, t.Hash, t.Parent)
		if err != nil {
			return err
		}
		out, err = scanTwt(tx.QueryRowContext(ctx, `INSERT INTO twts (feed_id, hash, hash_version, created, ts_raw, text, parent, root, first_seen, held)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 1) RETURNING `+twtReturning, feedID, t.Hash, t.Version, ms(t.Created), t.TsRaw, t.Text, t.Parent, root, ms(now)))
		if err != nil {
			return err
		}
		return insertMentions(ctx, tx, out.ID, t.Mentions)
	})
	return out, err
}

// insertMentions records whom a twt mentions, by the address of the feed
// the pod knows them by.
func insertMentions(ctx context.Context, tx *sql.Tx, twtID int64, norms []string) error {
	for _, m := range norms {
		if _, err := tx.ExecContext(ctx, `INSERT INTO mentions (norm, twt_id)
			VALUES (COALESCE((SELECT f.norm FROM feed_aliases a JOIN feeds f ON f.id = a.feed_id WHERE a.norm = ?1), ?1), ?2)
			ON CONFLICT DO NOTHING`, m, twtID); err != nil {
			return err
		}
	}
	return nil
}

// HeldTwts are a feed's held twts, oldest first.
func (s *Store) HeldTwts(ctx context.Context, feedID int64) ([]Twt, error) {
	return s.twts(ctx, "SELECT "+twtCols+" FROM twts t WHERE t.feed_id = ? AND t.held = 1 ORDER BY t.created, t.id", feedID)
}

// ReplaceHeld rewrites a held twt: an edit, so a new hash for new text at
// the same time.
func (s *Store) ReplaceHeld(ctx context.Context, id int64, t NewTwt) (Twt, error) {
	var out Twt
	err := s.tx(ctx, func(tx *sql.Tx) error {
		root, err := rootOf(ctx, tx, t.Hash, t.Parent)
		if err != nil {
			return err
		}
		out, err = scanTwt(tx.QueryRowContext(ctx, `UPDATE twts SET hash = ?, hash_version = ?, text = ?, parent = ?, root = ?
			WHERE id = ? AND held = 1 RETURNING `+twtReturning, t.Hash, t.Version, t.Text, t.Parent, root, id))
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM mentions WHERE twt_id = ?", id); err != nil {
			return err
		}
		return insertMentions(ctx, tx, id, t.Mentions)
	})
	return out, err
}

// DeleteHeld drops a held twt.
func (s *Store) DeleteHeld(ctx context.Context, id int64) error {
	return s.exec1(ctx, "DELETE FROM twts WHERE id = ? AND held = 1", id)
}

// HoldUntil is when a user's held twts go out; zero when none wait.
func (s *Store) HoldUntil(ctx context.Context, userID int64) (time.Time, error) {
	var at int64
	err := s.r.QueryRowContext(ctx, "SELECT hold_until FROM users WHERE id = ?", userID).Scan(&at)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, ErrNotFound
	}
	if at == 0 {
		return time.Time{}, err
	}
	return time.UnixMilli(at), err
}

// SetHoldUntil sets when a user's held twts go out; zero clears it.
func (s *Store) SetHoldUntil(ctx context.Context, userID int64, at time.Time) error {
	var v int64
	if !at.IsZero() {
		v = ms(at)
	}
	return s.exec1(ctx, "UPDATE users SET hold_until = ? WHERE id = ?", v, userID)
}

// Holds lists who has a hold, and until when, soonest first.
func (s *Store) Holds(ctx context.Context) (map[int64]time.Time, error) {
	rows, err := s.r.QueryContext(ctx, "SELECT id, hold_until FROM users WHERE hold_until > 0")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]time.Time{}
	for rows.Next() {
		var id, at int64
		if err := rows.Scan(&id, &at); err != nil {
			return nil, err
		}
		out[id] = time.UnixMilli(at)
	}
	return out, rows.Err()
}

// Aliases.

// ErrAliasTaken: another feed on the pod already has that address.
var ErrAliasTaken = errors.New("another feed here has that address")

// AddAlias gives a feed the pod hosts another address. Mentions of it now
// mention the feed, and a copy the pod fetched from that address merges
// into it: its followers follow the feed, and its twts, with their read
// marks and bookmarks, become the feed's.
func (s *Store) AddAlias(ctx context.Context, feedID int64, url, norm string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		var canon string
		if err := tx.QueryRowContext(ctx, "SELECT norm FROM feeds WHERE id = ?", feedID).Scan(&canon); err != nil {
			return err
		}
		if canon == norm {
			return nil
		}
		if err := mergeCopy(ctx, tx, feedID, norm); err != nil {
			return err
		}
		if err := dropFetchedAlias(ctx, tx, norm); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, "INSERT INTO feed_aliases (norm, url, feed_id) VALUES (?, ?, ?) ON CONFLICT (norm) DO UPDATE SET url = excluded.url WHERE feed_id = excluded.feed_id",
			norm, url, feedID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrAliasTaken
		}
		if err := moveFollower(ctx, tx, norm, feedID); err != nil {
			return err
		}
		return moveMentions(ctx, tx, norm, canon)
	})
}

// mergeCopy merges a copy the pod fetched from norm into the feed: its
// followers follow the feed, and its twts become the feed's. Another
// feed of someone here can't be merged.
func mergeCopy(ctx context.Context, tx *sql.Tx, feedID int64, norm string) error {
	var remote, local sql.NullInt64
	err := tx.QueryRowContext(ctx, "SELECT id, local_user_id FROM feeds WHERE norm = ? AND id != ?", norm, feedID).Scan(&remote, &local)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return nil
	case err != nil:
		return err
	case local.Valid:
		return ErrAliasTaken
	}
	return merge(ctx, tx, feedID, remote.Int64)
}

// merge folds feed from into feed into, then deletes it: its followers
// and mutes, its twts with their read marks and bookmarks (a twt both
// hold stays into's, and takes the marks), its other addresses, and whom
// it's known to follow.
func merge(ctx context.Context, tx *sql.Tx, into, from int64) error {
	var norm string
	if err := tx.QueryRowContext(ctx, "SELECT norm FROM feeds WHERE id = ?", from).Scan(&norm); err != nil {
		return err
	}
	if err := moveFollower(ctx, tx, norm, into); err != nil {
		return err
	}
	for _, q := range []string{
		"UPDATE OR IGNORE subscriptions SET feed_id = :into WHERE feed_id = :from",
		"UPDATE OR IGNORE mutes SET feed_id = :into WHERE feed_id = :from",
		`INSERT OR IGNORE INTO unread (user_id, twt_id) SELECT x.user_id, k.id FROM unread x
			JOIN twts t ON t.id = x.twt_id JOIN twts k ON k.feed_id = :into AND k.hash = t.hash WHERE t.feed_id = :from`,
		`INSERT OR IGNORE INTO bookmarks (user_id, twt_id, created_at) SELECT b.user_id, k.id, b.created_at FROM bookmarks b
			JOIN twts t ON t.id = b.twt_id JOIN twts k ON k.feed_id = :into AND k.hash = t.hash WHERE t.feed_id = :from`,
		// The pod has had each twt since the first of the copies brought it.
		`UPDATE twts SET first_seen = (SELECT min(t.first_seen, twts.first_seen) FROM twts t WHERE t.feed_id = :from AND t.hash = twts.hash)
			WHERE feed_id = :into AND EXISTS (SELECT 1 FROM twts t WHERE t.feed_id = :from AND t.hash = twts.hash)`,
		"UPDATE OR IGNORE twts SET feed_id = :into WHERE feed_id = :from",
		"UPDATE feed_aliases SET feed_id = :into WHERE feed_id = :from",
		"DELETE FROM feeds WHERE id = :from",
	} {
		if _, err := tx.ExecContext(ctx, q, sql.Named("into", into), sql.Named("from", from)); err != nil {
			return err
		}
	}
	return nil
}

// dropFetchedAlias forgets an address the pod learned a fetched feed by,
// as when merging copies: a feed someone here has there now is what it
// serves.
func dropFetchedAlias(ctx context.Context, tx *sql.Tx, norm string) error {
	_, err := tx.ExecContext(ctx, "DELETE FROM feed_aliases WHERE norm = ? AND feed_id IN (SELECT id FROM feeds WHERE local_user_id IS NULL)", norm)
	return err
}

// moveMentions makes mentions of one address mentions of another.
func moveMentions(ctx context.Context, tx *sql.Tx, from, to string) error {
	if _, err := tx.ExecContext(ctx, "UPDATE OR IGNORE mentions SET norm = ? WHERE norm = ?", to, from); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "DELETE FROM mentions WHERE norm = ?", from)
	return err
}

// SetFeedURL gives a feed the pod hosts a new main address, the one the
// pod knows it by; the old one stays as another of its addresses.
func (s *Store) SetFeedURL(ctx context.Context, feedID int64, url, norm string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		var oldURL, oldNorm string
		if err := tx.QueryRowContext(ctx, "SELECT url, norm FROM feeds WHERE id = ? AND local_user_id IS NOT NULL", feedID).Scan(&oldURL, &oldNorm); errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if oldNorm == norm {
			_, err := tx.ExecContext(ctx, "UPDATE feeds SET url = ? WHERE id = ?", url, feedID)
			return err
		}
		if err := dropFetchedAlias(ctx, tx, norm); err != nil {
			return err
		}
		var owner int64
		switch err := tx.QueryRowContext(ctx, "SELECT feed_id FROM feed_aliases WHERE norm = ?", norm).Scan(&owner); {
		case err == nil && owner != feedID:
			return ErrAliasTaken
		case err != nil && !errors.Is(err, sql.ErrNoRows):
			return err
		}
		if err := mergeCopy(ctx, tx, feedID, norm); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM feed_aliases WHERE norm = ?", norm); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE feeds SET url = ?, norm = ? WHERE id = ?", url, norm, feedID); err != nil {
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
}

// RemoveAlias drops one of a feed's addresses.
func (s *Store) RemoveAlias(ctx context.Context, feedID int64, norm string) error {
	_, err := s.w.ExecContext(ctx, "DELETE FROM feed_aliases WHERE norm = ? AND feed_id = ?", norm, feedID)
	return err
}

// Aliases are a feed's other addresses.
func (s *Store) Aliases(ctx context.Context, feedID int64) ([]string, error) {
	rows, err := s.r.QueryContext(ctx, "SELECT url FROM feed_aliases WHERE feed_id = ? ORDER BY url", feedID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var u string
		if err := rows.Scan(&u); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// Domains.

// Domain is a custom domain that serves a person's feed.
type Domain struct {
	Host       string
	UserID     int64
	FeedPath   string // where on the host the feed is, such as /twtxt.txt
	Token      string // the TXT record that proves the host is theirs
	VerifiedAt int64  // Unix ms; 0 until verified
	CreatedAt  int64
}

// ErrDomainTaken: someone already added that host.
var ErrDomainTaken = errors.New("that domain is already on this pod")

const domainCols = "host, user_id, feed_path, token, verified_at, created_at"

func scanDomain(row scanner) (Domain, error) {
	var d Domain
	err := row.Scan(&d.Host, &d.UserID, &d.FeedPath, &d.Token, &d.VerifiedAt, &d.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return d, ErrNotFound
	}
	return d, err
}

// AddDomain adds a host for a user to verify, unless it's taken, as one
// of the pod's domains too.
func (s *Store) AddDomain(ctx context.Context, d Domain) error {
	res, err := s.w.ExecContext(ctx, "INSERT INTO domains ("+domainCols+`) SELECT ?1, ?2, ?3, ?4, 0, ?5
		WHERE NOT EXISTS (SELECT 1 FROM pod_domains WHERE host = ?1) ON CONFLICT (host) DO NOTHING`,
		d.Host, d.UserID, d.FeedPath, d.Token, d.CreatedAt)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrDomainTaken
	}
	return nil
}

// DomainByHost finds a host, verified or not.
func (s *Store) DomainByHost(ctx context.Context, host string) (Domain, error) {
	return scanDomain(s.r.QueryRowContext(ctx, "SELECT "+domainCols+" FROM domains WHERE host = ?", host))
}

// Domains lists a user's hosts.
func (s *Store) Domains(ctx context.Context, userID int64) ([]Domain, error) {
	rows, err := s.r.QueryContext(ctx, "SELECT "+domainCols+" FROM domains WHERE user_id = ? ORDER BY created_at", userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Domain
	for rows.Next() {
		d, err := scanDomain(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// DomainWithOwner is a domain and the nick of whoever added it.
type DomainWithOwner struct {
	Domain
	Owner string
}

// AllDomains lists every domain on the pod, for its admin.
func (s *Store) AllDomains(ctx context.Context) ([]DomainWithOwner, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT d.host, d.user_id, d.feed_path, d.token, d.verified_at, d.created_at, u.nick
		FROM domains d JOIN users u ON u.id = d.user_id ORDER BY d.host`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DomainWithOwner
	for rows.Next() {
		var d DomainWithOwner
		if err := rows.Scan(&d.Host, &d.UserID, &d.FeedPath, &d.Token, &d.VerifiedAt, &d.CreatedAt, &d.Owner); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// VerifyDomain marks a host verified.
func (s *Store) VerifyDomain(ctx context.Context, host string, at time.Time) error {
	return s.exec1(ctx, "UPDATE domains SET verified_at = ? WHERE host = ? AND verified_at = 0", ms(at), host)
}

// DeleteDomain removes one of a user's hosts.
func (s *Store) DeleteDomain(ctx context.Context, host string, userID int64) error {
	return s.exec1(ctx, "DELETE FROM domains WHERE host = ? AND user_id = ?", host, userID)
}

// Pod domains.

// PodDomain is a domain an admin added for everyone here: it serves the
// feed of whoever uses it at /~nick/twtxt.txt.
type PodDomain struct {
	Host      string
	CreatedAt int64
	Users     int // how many use it
}

const podDomainCols = "d.host, d.created_at, (SELECT count(*) FROM pod_domain_users u WHERE u.host = d.host)"

func scanPodDomain(row scanner) (PodDomain, error) {
	var d PodDomain
	err := row.Scan(&d.Host, &d.CreatedAt, &d.Users)
	if errors.Is(err, sql.ErrNoRows) {
		return d, ErrNotFound
	}
	return d, err
}

// AddPodDomain adds a pod domain, unless the host is taken, as someone's
// own domain too.
func (s *Store) AddPodDomain(ctx context.Context, host string, now time.Time) error {
	res, err := s.w.ExecContext(ctx, `INSERT INTO pod_domains (host, created_at) SELECT ?1, ?2
		WHERE NOT EXISTS (SELECT 1 FROM domains WHERE host = ?1) ON CONFLICT (host) DO NOTHING`, host, ms(now))
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrDomainTaken
	}
	return nil
}

// PodDomainByHost finds a pod domain.
func (s *Store) PodDomainByHost(ctx context.Context, host string) (PodDomain, error) {
	return scanPodDomain(s.r.QueryRowContext(ctx, "SELECT "+podDomainCols+" FROM pod_domains d WHERE d.host = ?", host))
}

// PodDomains lists the pod domains by host.
func (s *Store) PodDomains(ctx context.Context) ([]PodDomain, error) {
	rows, err := s.r.QueryContext(ctx, "SELECT "+podDomainCols+" FROM pod_domains d ORDER BY d.host")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PodDomain
	for rows.Next() {
		d, err := scanPodDomain(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// DeletePodDomain removes a pod domain, and whoever used it stops.
func (s *Store) DeletePodDomain(ctx context.Context, host string) error {
	return s.exec1(ctx, "DELETE FROM pod_domains WHERE host = ?", host)
}

// PodDomainUsers are the users of a pod domain.
func (s *Store) PodDomainUsers(ctx context.Context, host string) ([]int64, error) {
	return s.ids(ctx, "SELECT user_id FROM pod_domain_users WHERE host = ? ORDER BY user_id", host)
}

// PodDomainsOf are the pod domains a user uses, by host.
func (s *Store) PodDomainsOf(ctx context.Context, userID int64) ([]string, error) {
	rows, err := s.r.QueryContext(ctx, "SELECT host FROM pod_domain_users WHERE user_id = ? ORDER BY host", userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var h string
		if err := rows.Scan(&h); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// UsesPodDomain says whether a user uses a pod domain.
func (s *Store) UsesPodDomain(ctx context.Context, host string, userID int64) (bool, error) {
	var one int
	err := s.r.QueryRowContext(ctx, "SELECT 1 FROM pod_domain_users WHERE host = ? AND user_id = ?", host, userID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// UsePodDomain makes a user use a pod domain.
func (s *Store) UsePodDomain(ctx context.Context, host string, userID int64, now time.Time) error {
	_, err := s.w.ExecContext(ctx, "INSERT INTO pod_domain_users (host, user_id, created_at) VALUES (?, ?, ?) ON CONFLICT DO NOTHING", host, userID, ms(now))
	return err
}

// StopPodDomain makes a user stop using a pod domain.
func (s *Store) StopPodDomain(ctx context.Context, host string, userID int64) error {
	_, err := s.w.ExecContext(ctx, "DELETE FROM pod_domain_users WHERE host = ? AND user_id = ?", host, userID)
	return err
}

// Hook runs.

// HookRun is one run of the publish hook.
type HookRun struct {
	ID       int64
	UserID   int64  // 0 once the account is deleted
	Nick     string // whose feed it was
	Action   string
	Started  time.Time
	Duration time.Duration
	OK       bool
	Output   string
}

// AddHookRun records a run, keeping the last 50 per user. The account may
// be gone by then, deleted with the feed the run removed: those runs are
// kept, 50 in all.
func (s *Store) AddHookRun(ctx context.Context, r HookRun) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		var user sql.NullInt64
		if err := tx.QueryRowContext(ctx, "SELECT id FROM users WHERE id = ?", r.UserID).Scan(&user); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO hook_runs (user_id, nick, action, started_at, duration_ms, ok, output) VALUES (?, ?, ?, ?, ?, ?, ?)",
			user, r.Nick, r.Action, ms(r.Started), r.Duration.Milliseconds(), r.OK, r.Output); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM hook_runs WHERE user_id IS ?1 AND id NOT IN
			(SELECT id FROM hook_runs WHERE user_id IS ?1 ORDER BY started_at DESC, id DESC LIMIT 50)`, user)
		return err
	})
}

const hookRunCols = "id, COALESCE(user_id, 0), nick, action, started_at, duration_ms, ok, output"

func (s *Store) hookRuns(ctx context.Context, q string, args ...any) ([]HookRun, error) {
	rows, err := s.r.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []HookRun
	for rows.Next() {
		var r HookRun
		var started, dur int64
		if err := rows.Scan(&r.ID, &r.UserID, &r.Nick, &r.Action, &started, &dur, &r.OK, &r.Output); err != nil {
			return nil, err
		}
		r.Started, r.Duration = time.UnixMilli(started), time.Duration(dur)*time.Millisecond
		out = append(out, r)
	}
	return out, rows.Err()
}

// HookRuns are a user's latest runs, newest first.
func (s *Store) HookRuns(ctx context.Context, userID int64, limit int) ([]HookRun, error) {
	return s.hookRuns(ctx, "SELECT "+hookRunCols+" FROM hook_runs WHERE user_id = ? ORDER BY started_at DESC, id DESC LIMIT ?", userID, limit)
}

// AllHookRuns are the pod's latest runs of the publish hook, newest first.
func (s *Store) AllHookRuns(ctx context.Context, limit int) ([]HookRun, error) {
	return s.hookRuns(ctx, "SELECT "+hookRunCols+" FROM hook_runs ORDER BY started_at DESC, id DESC LIMIT ?", limit)
}

// ApplyArchive takes in an archive of a feed: its twts are the feed's
// history, so they reach no one as news and are never gone for being
// missing from the feed. A twt the pod saw in the feed, gone from it since
// the feed rotated it out, is archived now rather than gone. It returns
// how many twts the archive gained.
func (s *Store) ApplyArchive(ctx context.Context, feedID int64, twts []NewTwt, now time.Time) (int, error) {
	n := 0
	err := s.tx(ctx, func(tx *sql.Tx) error {
		for _, t := range twts {
			back, err := bringBack(ctx, tx, feedID, t, true)
			if err != nil {
				return err
			}
			if back {
				n++
				continue
			}
			root, err := rootOf(ctx, tx, t.Hash, t.Parent)
			if err != nil {
				return err
			}
			res, err := tx.ExecContext(ctx, `INSERT INTO twts (feed_id, hash, hash_version, created, ts_raw, text, parent, root, first_seen, archived)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 1) ON CONFLICT (feed_id, hash) DO NOTHING`, feedID, t.Hash, t.Version, ms(t.Created), t.TsRaw, t.Text, t.Parent, root, ms(now))
			if err != nil {
				return err
			}
			if k, _ := res.RowsAffected(); k == 0 {
				continue
			}
			n++
			id, _ := res.LastInsertId()
			if root != t.Hash {
				if _, err := tx.ExecContext(ctx, "UPDATE twts SET root = ? WHERE root = ? AND id != ?", root, t.Hash, id); err != nil {
					return err
				}
			}
			if err := insertMentions(ctx, tx, id, t.Mentions); err != nil {
				return err
			}
		}
		return nil
	})
	return n, err
}

// MarkArchived records that twts of a feed moved out of it into one of its
// archives, so that their leaving the feed isn't taken for a deletion.
// What people marked on them stays.
func (s *Store) MarkArchived(ctx context.Context, feedID int64, hashes []string) error {
	b, _ := json.Marshal(hashes)
	_, err := s.w.ExecContext(ctx, `UPDATE twts SET archived = 1
		WHERE feed_id = ? AND present = 1 AND held = 0 AND hash IN (SELECT value FROM json_each(?))`, feedID, string(b))
	return err
}

// HasTwts says whether a feed has anything in it, held twts included.
func (s *Store) HasTwts(ctx context.Context, feedID int64) (bool, error) {
	var one int
	err := s.r.QueryRowContext(ctx, "SELECT 1 FROM twts WHERE feed_id = ? AND (present = 1 OR held = 1) LIMIT 1", feedID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}
