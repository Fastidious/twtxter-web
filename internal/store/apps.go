package store

import (
	"context"
	"time"
)

// App is a program connected to an account, such as twtxter in a terminal.
type App struct {
	ID        int64
	UserID    int64
	Name      string
	CreatedAt time.Time
	UsedAt    time.Time // zero: never
	IP        string    // where it was last used from
}

const appCols = "a.id, a.user_id, a.name, a.created_at, a.used_at, a.ip"

func (a *App) dest(created, used *int64) []any {
	return []any{&a.ID, &a.UserID, &a.Name, created, used, &a.IP}
}

func (a *App) times(created, used int64) {
	a.CreatedAt = time.UnixMilli(created)
	if used != 0 {
		a.UsedAt = time.UnixMilli(used)
	}
}

// CreateApp connects an app to an account, under the hash of its token.
// ErrNotFound if the account is gone or disabled.
func (s *Store) CreateApp(ctx context.Context, userID int64, tokenHash []byte, name, ip string) (App, error) {
	a := App{UserID: userID, Name: name, IP: ip, CreatedAt: s.now()}
	res, err := s.w.ExecContext(ctx, `INSERT INTO apps (user_id, token_hash, name, created_at, ip)
		SELECT id, ?, ?, ?, ? FROM users WHERE id = ? AND disabled_at IS NULL`, tokenHash, name, ms(a.CreatedAt), ip, userID)
	if err != nil {
		return App{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return App{}, ErrNotFound
	}
	a.ID, err = res.LastInsertId()
	return a, err
}

// AppUser returns the account an app's token is for, and the app, or
// ErrNotFound if the token is unknown or the account disabled.
func (s *Store) AppUser(ctx context.Context, tokenHash []byte) (User, App, error) {
	var a App
	var created, used int64
	u, err := scanUser(s.r.QueryRowContext(ctx, `SELECT a.*, `+userCols+` FROM users
		JOIN (SELECT id AS a_id, user_id, name, created_at AS c, used_at, ip FROM apps WHERE token_hash = ?) a
		ON a.user_id = users.id WHERE disabled_at IS NULL`, tokenHash), a.dest(&created, &used)...)
	if err != nil {
		return User{}, App{}, err
	}
	a.times(created, used)
	return u, a, nil
}

// TouchApp notes an app was used, and from where.
func (s *Store) TouchApp(ctx context.Context, id int64, ip string) error {
	_, err := s.w.ExecContext(ctx, "UPDATE apps SET used_at = ?, ip = ? WHERE id = ?", ms(s.now()), ip, id)
	return err
}

// HasApp says whether an app is still connected.
func (s *Store) HasApp(ctx context.Context, id int64) (bool, error) {
	var n int
	err := s.r.QueryRowContext(ctx, "SELECT count(*) FROM apps WHERE id = ?", id).Scan(&n)
	return n > 0, err
}

// Apps are the apps connected to an account, oldest first.
func (s *Store) Apps(ctx context.Context, userID int64) ([]App, error) {
	rows, err := s.r.QueryContext(ctx, "SELECT "+appCols+" FROM apps a WHERE a.user_id = ? ORDER BY a.id", userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []App
	for rows.Next() {
		var a App
		var created, used int64
		if err := rows.Scan(a.dest(&created, &used)...); err != nil {
			return nil, err
		}
		a.times(created, used)
		out = append(out, a)
	}
	return out, rows.Err()
}

// DeleteApp disconnects one of a person's apps, or says ErrNotFound.
func (s *Store) DeleteApp(ctx context.Context, userID, id int64) error {
	res, err := s.w.ExecContext(ctx, "DELETE FROM apps WHERE id = ? AND user_id = ?", id, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

const (
	// AppIdle is how long an app stays connected unused.
	AppIdle = 90 * 24 * time.Hour
	// An app approved that never picked up its token, or lost it.
	appUnclaimed = time.Hour
)

// PruneApps disconnects the apps unused for AppIdle, and those that never
// got their token.
func (s *Store) PruneApps(ctx context.Context) (int64, error) {
	now := s.now()
	res, err := s.w.ExecContext(ctx, "DELETE FROM apps WHERE (used_at = 0 AND created_at <= ?) OR (used_at != 0 AND used_at <= ?)",
		ms(now.Add(-appUnclaimed)), ms(now.Add(-AppIdle)))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
