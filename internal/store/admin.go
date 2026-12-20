package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// What the pod's admins see and change.

// UserStats is what an admin sees of an account besides the account.
type UserStats struct {
	InvitedBy string    // the inviter's nick
	SeenAt    time.Time // the last request in any session or app; zero when none is left
	Twts      int       // in their feed, held ones aside
	Following int
	Passkeys  int
}

// AllUserStats are every account's stats, by account.
func (s *Store) AllUserStats(ctx context.Context) (map[int64]UserStats, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT u.id, COALESCE(i.nick, ''),
		MAX(COALESCE((SELECT MAX(ss.seen_at) FROM sessions ss WHERE ss.user_id = u.id), 0),
			COALESCE((SELECT MAX(a.used_at) FROM apps a WHERE a.user_id = u.id), 0)),
		(SELECT COUNT(*) FROM twts t JOIN feeds f ON f.id = t.feed_id WHERE f.local_user_id = u.id AND t.present AND NOT t.held),
		(SELECT COUNT(*) FROM subscriptions sb WHERE sb.user_id = u.id AND sb.kind = 'follow'),
		(SELECT COUNT(*) FROM passkeys p WHERE p.user_id = u.id)
		FROM users u LEFT JOIN users i ON i.id = u.invited_by`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]UserStats{}
	for rows.Next() {
		var id, seen int64
		var st UserStats
		if err := rows.Scan(&id, &st.InvitedBy, &seen, &st.Twts, &st.Following, &st.Passkeys); err != nil {
			return nil, err
		}
		if seen > 0 {
			st.SeenAt = time.UnixMilli(seen)
		}
		out[id] = st
	}
	return out, rows.Err()
}

// SetDisabled disables an account, or enables it again. A disabled account
// can't sign in, and loses its sessions, apps, push subscriptions and any
// password reset; its feed stays where it is.
func (s *Store) SetDisabled(ctx context.Context, id int64, disabled bool) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		q, args := "UPDATE users SET disabled_at = NULL WHERE id = ?", []any{id}
		if disabled {
			q, args = "UPDATE users SET disabled_at = COALESCE(disabled_at, ?) WHERE id = ?", []any{ms(s.now()), id}
		}
		res, err := tx.ExecContext(ctx, q, args...)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		if !disabled {
			return nil
		}
		for _, q := range []string{
			"DELETE FROM sessions WHERE user_id = ?",
			"DELETE FROM apps WHERE user_id = ?",
			"DELETE FROM push_subscriptions WHERE user_id = ?",
			"DELETE FROM password_resets WHERE user_id = ?",
		} {
			if _, err := tx.ExecContext(ctx, q, id); err != nil {
				return err
			}
		}
		return nil
	})
}

// usersSeqKey keeps, as an integer, the highest id an account ever had,
// so a deleted account's id is never given again.
const usersSeqKey = "users_seq"

// Deleted is what deleting an account leaves for the pod to do.
type Deleted struct {
	FeedURL   string   // the feed's main address
	Followers []int64  // the people here who followed the feed
	Uploads   []Upload // their files are still on disk
}

// DeleteUser deletes an account and everything that's its: its feed and
// twts, sessions, settings, uploads, domains, passkeys and invites. The
// people here who followed the feed no longer do; their feed files still
// say they do, and the files on disk stay, for the caller. Its nick is
// free again. ErrNotFound if there's no such account.
func (s *Store) DeleteUser(ctx context.Context, id int64) (Deleted, error) {
	var d Deleted
	err := s.tx(ctx, func(tx *sql.Tx) error {
		d = Deleted{}
		err := tx.QueryRowContext(ctx, "SELECT url FROM feeds WHERE local_user_id = ?", id).Scan(&d.FeedURL)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT s.user_id FROM subscriptions s JOIN feeds f ON f.id = s.feed_id
			WHERE f.local_user_id = ? AND s.kind = 'follow' ORDER BY s.user_id`, id)
		if err != nil {
			return err
		}
		for rows.Next() {
			var f int64
			if err := rows.Scan(&f); err != nil {
				rows.Close()
				return err
			}
			d.Followers = append(d.Followers, f)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if rows, err = tx.QueryContext(ctx, "SELECT "+uploadCols+" FROM uploads WHERE user_id = ?", id); err != nil {
			return err
		}
		for rows.Next() {
			u, err := scanUpload(rows)
			if err != nil {
				rows.Close()
				return err
			}
			d.Uploads = append(d.Uploads, u)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		// The highest id so far, so no one new gets this one: what still
		// knows the account by its id, a running hook say, never takes
		// someone new for it.
		if _, err := tx.ExecContext(ctx, `INSERT INTO pod_kv (key, value) SELECT ?, MAX(id) FROM users WHERE true
			ON CONFLICT (key) DO UPDATE SET value = max(value, excluded.value)`, usersSeqKey); err != nil {
			return err
		}
		// Nor does it follow anyone any more: its nick, and so its address,
		// may be someone else's next.
		if _, err := tx.ExecContext(ctx, "DELETE FROM followers WHERE norm IN (SELECT norm FROM feeds WHERE local_user_id = ?)", id); err != nil {
			return err
		}
		// The rest goes with the account, by its foreign keys.
		res, err := tx.ExecContext(ctx, "DELETE FROM users WHERE id = ?", id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return nil
	})
	return d, err
}

// AllInvites lists the pod's invites, newest first.
func (s *Store) AllInvites(ctx context.Context) ([]Invite, error) {
	rows, err := s.r.QueryContext(ctx, "SELECT "+inviteCols+inviteFrom+" ORDER BY i.created_at DESC, i.id DESC LIMIT 500")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Invite
	for rows.Next() {
		inv, err := scanInvite(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, inv)
	}
	return out, rows.Err()
}

// WithdrawInvite withdraws anyone's open invite, for an admin, giving it
// back to whoever made it if it used one of theirs. ErrNotFound if there's
// no such open invite.
func (s *Store) WithdrawInvite(ctx context.Context, id int64) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		now := ms(s.now())
		var by int64
		var admin bool
		err := tx.QueryRowContext(ctx, `SELECT i.created_by, u.is_admin FROM invites i JOIN users u ON u.id = i.created_by
			WHERE i.id = ? AND i.used_at IS NULL AND i.revoked_at IS NULL AND i.expires_at > ?`, id, now).Scan(&by, &admin)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE invites SET revoked_at = ? WHERE id = ?", now, id); err != nil {
			return err
		}
		if admin {
			return nil
		}
		_, err = tx.ExecContext(ctx, "UPDATE users SET invite_quota = invite_quota + 1 WHERE id = ?", by)
		return err
	})
}

// feedTrouble are the statuses of a feed the pod fails to fetch.
const feedTrouble = "('error', 'gone', 'cert_changed')"

// followed is true of a fetched feed someone reads.
const followed = "f.local_user_id IS NULL AND EXISTS (SELECT 1 FROM subscriptions sb WHERE sb.feed_id = f.id)"

// FailingFeed is a feed someone reads that the pod can't fetch.
type FailingFeed struct {
	Feed
	Readers int
}

// FailingFeeds are the feeds people read that failed their last fetch,
// longest failing first.
func (s *Store) FailingFeeds(ctx context.Context, limit int) ([]FailingFeed, error) {
	rows, err := s.r.QueryContext(ctx, "SELECT "+feedCols+", (SELECT COUNT(*) FROM subscriptions sb WHERE sb.feed_id = f.id) FROM feeds f WHERE "+
		followed+" AND f.status IN "+feedTrouble+" ORDER BY f.failures DESC, f.url LIMIT ?", limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []FailingFeed
	for rows.Next() {
		var ff FailingFeed
		f, err := scanFeed(rows, &ff.Readers)
		if err != nil {
			return nil, err
		}
		ff.Feed = f
		out = append(out, ff)
	}
	return out, rows.Err()
}

// PodStats count what the pod holds.
type PodStats struct {
	People, Admins, Disabled int // accounts: Disabled aside from the other two
	OpenInvites              int
	Feeds, Failing           int // fetched feeds someone reads, and those failing
	Twts, LocalTwts          int // held ones aside, and those gone from their feeds
	PendingCerts             int
}

// Stats counts what the pod holds.
func (s *Store) Stats(ctx context.Context) (PodStats, error) {
	var st PodStats
	err := s.r.QueryRowContext(ctx, `SELECT
		(SELECT COUNT(*) FROM users WHERE disabled_at IS NULL),
		(SELECT COUNT(*) FROM users WHERE disabled_at IS NULL AND is_admin),
		(SELECT COUNT(*) FROM users WHERE disabled_at IS NOT NULL),
		(SELECT COUNT(*) FROM invites WHERE used_at IS NULL AND revoked_at IS NULL AND expires_at > ?),
		(SELECT COUNT(*) FROM feeds f WHERE `+followed+`),
		(SELECT COUNT(*) FROM feeds f WHERE `+followed+` AND f.status IN `+feedTrouble+`),
		(SELECT COUNT(*) FROM twts WHERE present AND NOT held),
		(SELECT COUNT(*) FROM twts t JOIN feeds f ON f.id = t.feed_id WHERE f.local_user_id IS NOT NULL AND t.present AND NOT t.held),
		(SELECT COUNT(*) FROM tls_pins WHERE pending != '')`, ms(s.now())).
		Scan(&st.People, &st.Admins, &st.Disabled, &st.OpenInvites, &st.Feeds, &st.Failing, &st.Twts, &st.LocalTwts, &st.PendingCerts)
	return st, err
}

// CountPendingCerts counts the servers whose new certificate waits for an
// admin's review.
func (s *Store) CountPendingCerts(ctx context.Context) (int, error) {
	var n int
	err := s.r.QueryRowContext(ctx, "SELECT COUNT(*) FROM tls_pins WHERE pending != ''").Scan(&n)
	return n, err
}

// FeedsWithCertChanged are the feeds waiting on a certificate review.
func (s *Store) FeedsWithCertChanged(ctx context.Context) ([]Feed, error) {
	rows, err := s.r.QueryContext(ctx, "SELECT "+feedCols+" FROM feeds f WHERE f.status = 'cert_changed' ORDER BY f.url")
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

// Password resets.

// CreateReset makes a password reset for an account, replacing any it had.
func (s *Store) CreateReset(ctx context.Context, userID int64, tokenHash []byte, by int64, expires time.Time) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM password_resets WHERE user_id = ?", userID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "INSERT INTO password_resets (token_hash, user_id, created_by, expires_at) VALUES (?, ?, ?, ?)",
			tokenHash, userID, by, ms(expires))
		return err
	})
}

const resetUser = "SELECT " + userCols + " FROM password_resets r JOIN users ON users.id = r.user_id WHERE r.token_hash = ? AND r.expires_at > ? AND disabled_at IS NULL"

// ResetUser is the account a password reset is for, while it's good:
// ErrNotFound once it's used, replaced or past its day, or the account is
// disabled.
func (s *Store) ResetUser(ctx context.Context, tokenHash []byte) (User, error) {
	return scanUser(s.r.QueryRowContext(ctx, resetUser, tokenHash, ms(s.now())))
}

// UseReset sets the account's new password, uses up the reset, and signs
// the account out everywhere, its apps too.
func (s *Store) UseReset(ctx context.Context, tokenHash []byte, passwordHash string) (User, error) {
	var u User
	err := s.tx(ctx, func(tx *sql.Tx) error {
		var err error
		if u, err = scanUser(tx.QueryRowContext(ctx, resetUser, tokenHash, ms(s.now()))); err != nil {
			return err
		}
		u.PasswordHash = passwordHash
		for _, q := range []string{
			"UPDATE users SET password_hash = ?2 WHERE id = ?1",
			"DELETE FROM password_resets WHERE user_id = ?1",
			"DELETE FROM sessions WHERE user_id = ?1",
			"DELETE FROM apps WHERE user_id = ?1",
		} {
			if _, err := tx.ExecContext(ctx, q, u.ID, passwordHash); err != nil {
				return err
			}
		}
		return nil
	})
	return u, err
}
