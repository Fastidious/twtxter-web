package store

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"errors"
	"time"
)

// User is a pod account.
type User struct {
	ID           int64
	Nick         string
	PasswordHash string
	IsAdmin      bool
	InvitedBy    int64 // 0: nobody (the first admin)
	InviteQuota  int
	CreatedAt    time.Time
	Disabled     bool
	// FollowsPublic: others may know whom they follow, from their feed's
	// "# follow" lines and the pod's User-Agent.
	FollowsPublic bool
	// StampClient: their feed names the pod's software, in "# client".
	StampClient bool
}

const userCols = "id, nick, password_hash, is_admin, COALESCE(invited_by, 0), invite_quota, created_at, disabled_at IS NOT NULL, follows_public, stamp_client"

type scanner interface{ Scan(...any) error }

// scanUser reads userCols, after any columns of the row that come first.
func scanUser(row scanner, before ...any) (User, error) {
	var u User
	var created int64
	err := row.Scan(append(before, &u.ID, &u.Nick, &u.PasswordHash, &u.IsAdmin, &u.InvitedBy, &u.InviteQuota, &created, &u.Disabled, &u.FollowsPublic, &u.StampClient)...)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	u.CreatedAt = time.UnixMilli(created)
	return u, err
}

// UserByID returns an account, or ErrNotFound.
func (s *Store) UserByID(ctx context.Context, id int64) (User, error) {
	return scanUser(s.r.QueryRowContext(ctx, "SELECT "+userCols+" FROM users WHERE id = ?", id))
}

// UserByNick returns an account, or ErrNotFound.
func (s *Store) UserByNick(ctx context.Context, nick string) (User, error) {
	return scanUser(s.r.QueryRowContext(ctx, "SELECT "+userCols+" FROM users WHERE nick = ?", nick))
}

// FirstAdmin returns the oldest admin account, or ErrNotFound before setup.
func (s *Store) FirstAdmin(ctx context.Context) (User, error) {
	return scanUser(s.r.QueryRowContext(ctx, "SELECT "+userCols+" FROM users WHERE is_admin AND disabled_at IS NULL ORDER BY id LIMIT 1"))
}

// Users lists every account, oldest first.
func (s *Store) Users(ctx context.Context) ([]User, error) {
	rows, err := s.r.QueryContext(ctx, "SELECT "+userCols+" FROM users ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// CountUsers counts the accounts; none means the pod still needs setting up.
func (s *Store) CountUsers(ctx context.Context) (int, error) {
	var n int
	err := s.r.QueryRowContext(ctx, "SELECT count(*) FROM users").Scan(&n)
	return n, err
}

// SetPassword replaces an account's password hash.
func (s *Store) SetPassword(ctx context.Context, id int64, hash string) error {
	return s.exec1(ctx, "UPDATE users SET password_hash = ? WHERE id = ?", hash, id)
}

// SetAdmin makes an account an admin, or not.
func (s *Store) SetAdmin(ctx context.Context, id int64, admin bool) error {
	return s.exec1(ctx, "UPDATE users SET is_admin = ? WHERE id = ?", admin, id)
}

// SetInviteQuota sets how many more people an account may invite.
// SetFollowsPublic says whether others may know whom a user follows: the
// feeds they follow, through the pod's User-Agent and whoFollows.
func (s *Store) SetFollowsPublic(ctx context.Context, id int64, public bool) error {
	return s.exec1(ctx, "UPDATE users SET follows_public = ? WHERE id = ?", public, id)
}

// SetStampClient says whether a user's feed names the pod's software.
func (s *Store) SetStampClient(ctx context.Context, id int64, on bool) error {
	return s.exec1(ctx, "UPDATE users SET stamp_client = ? WHERE id = ?", on, id)
}

func (s *Store) SetInviteQuota(ctx context.Context, id int64, n int) error {
	return s.exec1(ctx, "UPDATE users SET invite_quota = ? WHERE id = ?", max(0, n), id)
}

// exec1 runs a write that must change exactly one row.
func (s *Store) exec1(ctx context.Context, q string, args ...any) error {
	res, err := s.w.ExecContext(ctx, q, args...)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) insertUser(ctx context.Context, tx *sql.Tx, nick, hash string, admin bool, invitedBy int64) (User, error) {
	var taken bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM users WHERE nick = ?)", nick).Scan(&taken); err != nil {
		return User{}, err
	}
	if taken {
		return User{}, ErrNickTaken
	}
	var by any
	if invitedBy != 0 {
		by = invitedBy
	}
	// Past every account's id, deleted ones too (see DeleteUser).
	return scanUser(tx.QueryRowContext(ctx, `INSERT INTO users (id, nick, password_hash, is_admin, invited_by, created_at)
		VALUES (max(COALESCE((SELECT MAX(id) FROM users), 0), COALESCE((SELECT value FROM pod_kv WHERE key = '`+usersSeqKey+`'), 0)) + 1,
			?, ?, ?, ?, ?) RETURNING `+userCols,
		nick, hash, admin, by, ms(s.now())))
}

// SetupTokenKey is where the setup token's hash waits until the first admin
// signs up.
const SetupTokenKey = "setup_token"

// Setup creates the first admin, if tokenHash is the setup token's; the
// token is spent with it.
func (s *Store) Setup(ctx context.Context, tokenHash []byte, nick, passwordHash string) (User, error) {
	var u User
	err := s.tx(ctx, func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM users").Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return ErrSetupDone
		}
		var want []byte
		err := tx.QueryRowContext(ctx, "SELECT value FROM pod_kv WHERE key = ?", SetupTokenKey).Scan(&want)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && subtle.ConstantTimeCompare(want, tokenHash) != 1) {
			return ErrSetupToken
		}
		if err != nil {
			return err
		}
		if u, err = s.insertUser(ctx, tx, nick, passwordHash, true, 0); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "DELETE FROM pod_kv WHERE key = ?", SetupTokenKey)
		return err
	})
	return u, err
}

// Join creates an account with an invite, which is spent with it.
func (s *Store) Join(ctx context.Context, codeHash []byte, nick, passwordHash string) (User, error) {
	var u User
	err := s.tx(ctx, func(tx *sql.Tx) error {
		inv, err := scanInvite(tx.QueryRowContext(ctx, "SELECT "+inviteCols+inviteFrom+" WHERE i.code_hash = ?", codeHash))
		if errors.Is(err, ErrNotFound) || (err == nil && inv.Status(s.now()) != InviteOpen) {
			return ErrInviteInvalid
		}
		if err != nil {
			return err
		}
		if u, err = s.insertUser(ctx, tx, nick, passwordHash, false, inv.CreatedBy); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "UPDATE invites SET used_by = ?, used_at = ? WHERE id = ?", u.ID, ms(s.now()), inv.ID)
		return err
	})
	return u, err
}

// Settings returns an account's stored preferences, as JSON, or ErrNotFound.
func (s *Store) Settings(ctx context.Context, userID int64) ([]byte, error) {
	var v []byte
	err := s.r.QueryRowContext(ctx, "SELECT json FROM user_settings WHERE user_id = ?", userID).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return v, err
}

// PutSettings stores an account's preferences.
func (s *Store) PutSettings(ctx context.Context, userID int64, json []byte) error {
	_, err := s.w.ExecContext(ctx, "INSERT INTO user_settings (user_id, json) VALUES (?, ?) ON CONFLICT (user_id) DO UPDATE SET json = excluded.json", userID, json)
	return err
}
