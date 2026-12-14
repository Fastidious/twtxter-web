package store

import (
	"context"
	"database/sql"
	"time"
)

// Session is a signed-in browser.
type Session struct {
	UserID    int64
	CreatedAt time.Time
	SeenAt    time.Time
	ExpiresAt time.Time
}

// CreateSession records a new session under the hash of its token.
func (s *Store) CreateSession(ctx context.Context, tokenHash []byte, userID int64, expires time.Time, userAgent, ip string) error {
	now := ms(s.now())
	_, err := s.w.ExecContext(ctx,
		"INSERT INTO sessions (token_hash, user_id, created_at, seen_at, expires_at, user_agent, ip) VALUES (?, ?, ?, ?, ?, ?, ?)",
		tokenHash, userID, now, now, ms(expires), truncate(userAgent, 300), ip)
	return err
}

// SessionUser returns the account behind a session token's hash, or
// ErrNotFound if the session is unknown, expired, or its account disabled.
func (s *Store) SessionUser(ctx context.Context, tokenHash []byte) (User, Session, error) {
	var created, seen, expires int64
	u, err := scanUser(s.r.QueryRowContext(ctx, `SELECT ss.c, ss.s, ss.e, `+userCols+` FROM users
		JOIN (SELECT user_id, created_at AS c, seen_at AS s, expires_at AS e FROM sessions WHERE token_hash = ? AND expires_at > ?) ss
		ON ss.user_id = users.id WHERE disabled_at IS NULL`, tokenHash, ms(s.now())), &created, &seen, &expires)
	if err != nil {
		return User{}, Session{}, err
	}
	return u, Session{UserID: u.ID, CreatedAt: time.UnixMilli(created), SeenAt: time.UnixMilli(seen), ExpiresAt: time.UnixMilli(expires)}, nil
}

// TouchSession notes the session was used, and moves its expiry.
func (s *Store) TouchSession(ctx context.Context, tokenHash []byte, expires time.Time) error {
	_, err := s.w.ExecContext(ctx, "UPDATE sessions SET seen_at = ?, expires_at = ? WHERE token_hash = ?", ms(s.now()), ms(expires), tokenHash)
	return err
}

// DeleteSession signs a session out.
func (s *Store) DeleteSession(ctx context.Context, tokenHash []byte) error {
	_, err := s.w.ExecContext(ctx, "DELETE FROM sessions WHERE token_hash = ?", tokenHash)
	return err
}

// DeleteSessions signs an account out everywhere but the session whose
// token hashes to except, if given, and disconnects its apps. It returns
// how many sessions it ended.
func (s *Store) DeleteSessions(ctx context.Context, userID int64, except []byte) (int64, error) {
	var n int64
	err := s.tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE user_id = ? AND token_hash IS NOT ?", userID, except)
		if err != nil {
			return err
		}
		n, _ = res.RowsAffected()
		_, err = tx.ExecContext(ctx, "DELETE FROM apps WHERE user_id = ?", userID)
		return err
	})
	return n, err
}

// PruneSessions deletes expired sessions.
func (s *Store) PruneSessions(ctx context.Context) (int64, error) {
	res, err := s.w.ExecContext(ctx, "DELETE FROM sessions WHERE expires_at <= ?", ms(s.now()))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
