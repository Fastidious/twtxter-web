package store

import (
	"context"
	"database/sql"
	"errors"
)

// PushSubscription is a browser where someone turned notifications on.
type PushSubscription struct {
	ID        int64
	UserID    int64
	Endpoint  string
	P256dh    string
	Auth      string
	CreatedAt int64
	UsedAt    int64
}

// MaxPushSubscriptions is how many browsers one person may get
// notifications in; a new one past it replaces the oldest.
const MaxPushSubscriptions = 20

// PutPushSubscription records a browser's subscription for a person. The
// same endpoint again (the browser signed in as someone else, or renewed
// its keys) replaces what was there.
func (s *Store) PutPushSubscription(ctx context.Context, p PushSubscription) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO push_subscriptions (user_id, endpoint, p256dh, auth, created_at) VALUES (?, ?, ?, ?, ?)
			ON CONFLICT (endpoint) DO UPDATE SET user_id = excluded.user_id, p256dh = excluded.p256dh, auth = excluded.auth, created_at = excluded.created_at`,
			p.UserID, p.Endpoint, p.P256dh, p.Auth, p.CreatedAt)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM push_subscriptions WHERE user_id = ? AND id NOT IN (
			SELECT id FROM push_subscriptions WHERE user_id = ? ORDER BY created_at DESC, id DESC LIMIT ?)`,
			p.UserID, p.UserID, MaxPushSubscriptions)
		return err
	})
}

// DeletePushSubscription forgets a browser; userID 0 forgets it whoever's
// it is (the push service said it's gone).
func (s *Store) DeletePushSubscription(ctx context.Context, userID int64, endpoint string) error {
	_, err := s.w.ExecContext(ctx, "DELETE FROM push_subscriptions WHERE endpoint = ? AND (? = 0 OR user_id = ?)", endpoint, userID, userID)
	return err
}

// PushSubscriptions are the browsers where a person gets notifications.
func (s *Store) PushSubscriptions(ctx context.Context, userID int64) ([]PushSubscription, error) {
	rows, err := s.r.QueryContext(ctx, "SELECT id, user_id, endpoint, p256dh, auth, created_at, used_at FROM push_subscriptions WHERE user_id = ? ORDER BY id", userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PushSubscription
	for rows.Next() {
		var p PushSubscription
		if err := rows.Scan(&p.ID, &p.UserID, &p.Endpoint, &p.P256dh, &p.Auth, &p.CreatedAt, &p.UsedAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// HasPushSubscription tells whether a person gets notifications anywhere.
func (s *Store) HasPushSubscription(ctx context.Context, userID int64) (bool, error) {
	var one int
	err := s.r.QueryRowContext(ctx, "SELECT 1 FROM push_subscriptions WHERE user_id = ? LIMIT 1", userID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// PushSent notes when a browser was last sent a notification.
func (s *Store) PushSent(ctx context.Context, id, at int64) error {
	_, err := s.w.ExecContext(ctx, "UPDATE push_subscriptions SET used_at = ? WHERE id = ?", at, id)
	return err
}
