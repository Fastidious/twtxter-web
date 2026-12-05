package store

import (
	"context"
	"database/sql"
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
		var remote sql.NullInt64
		if err := tx.QueryRowContext(ctx, "SELECT norm FROM feeds WHERE id = ?", feedID).Scan(&canon); err != nil {
			return err
		}
		if canon == norm {
			return nil
		}
		var local sql.NullInt64
		err := tx.QueryRowContext(ctx, "SELECT id, local_user_id FROM feeds WHERE norm = ?", norm).Scan(&remote, &local)
		switch {
		case err == nil && local.Valid:
			return ErrAliasTaken
		case err != nil && !errors.Is(err, sql.ErrNoRows):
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
		if _, err := tx.ExecContext(ctx, "UPDATE OR IGNORE mentions SET norm = ? WHERE norm = ?", canon, norm); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM mentions WHERE norm = ?", norm); err != nil {
			return err
		}
		if remote.Valid {
			if _, err := tx.ExecContext(ctx, "UPDATE OR IGNORE subscriptions SET feed_id = ? WHERE feed_id = ?", feedID, remote.Int64); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "UPDATE OR IGNORE twts SET feed_id = ? WHERE feed_id = ?", feedID, remote.Int64); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "DELETE FROM feeds WHERE id = ?", remote.Int64); err != nil {
				return err
			}
		}
		return nil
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

// AddDomain adds a host for a user to verify.
func (s *Store) AddDomain(ctx context.Context, d Domain) error {
	res, err := s.w.ExecContext(ctx, "INSERT INTO domains ("+domainCols+") VALUES (?, ?, ?, ?, 0, ?) ON CONFLICT (host) DO NOTHING",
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

// Hook runs.

// HookRun is one run of the publish hook.
type HookRun struct {
	ID       int64
	UserID   int64
	Action   string
	Started  time.Time
	Duration time.Duration
	OK       bool
	Output   string
}

// AddHookRun records a run, keeping the last 50 per user.
func (s *Store) AddHookRun(ctx context.Context, r HookRun) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "INSERT INTO hook_runs (user_id, action, started_at, duration_ms, ok, output) VALUES (?, ?, ?, ?, ?, ?)",
			r.UserID, r.Action, ms(r.Started), r.Duration.Milliseconds(), r.OK, r.Output); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM hook_runs WHERE user_id = ?1 AND id NOT IN
			(SELECT id FROM hook_runs WHERE user_id = ?1 ORDER BY started_at DESC, id DESC LIMIT 50)`, r.UserID)
		return err
	})
}

// HookRuns are a user's latest runs, newest first.
func (s *Store) HookRuns(ctx context.Context, userID int64, limit int) ([]HookRun, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT id, user_id, action, started_at, duration_ms, ok, output FROM hook_runs
		WHERE user_id = ? ORDER BY started_at DESC, id DESC LIMIT ?`, userID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []HookRun
	for rows.Next() {
		var r HookRun
		var started, dur int64
		if err := rows.Scan(&r.ID, &r.UserID, &r.Action, &started, &dur, &r.OK, &r.Output); err != nil {
			return nil, err
		}
		r.Started, r.Duration = time.UnixMilli(started), time.Duration(dur)*time.Millisecond
		out = append(out, r)
	}
	return out, rows.Err()
}

// ApplyArchive takes in an archive of a feed: its twts are the feed's
// history, so they reach no one as news and are never gone for being
// missing from the feed. It returns how many were new.
func (s *Store) ApplyArchive(ctx context.Context, feedID int64, twts []NewTwt, now time.Time) (int, error) {
	n := 0
	err := s.tx(ctx, func(tx *sql.Tx) error {
		for _, t := range twts {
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

// HasTwts says whether a feed has anything in it, held twts included.
func (s *Store) HasTwts(ctx context.Context, feedID int64) (bool, error) {
	var one int
	err := s.r.QueryRowContext(ctx, "SELECT 1 FROM twts WHERE feed_id = ? AND (present = 1 OR held = 1) LIMIT 1", feedID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}
