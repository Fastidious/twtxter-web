package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// ErrNoQuota means the account may not invite anyone else.
var ErrNoQuota = errors.New("no invites left")

// Invite is a single-use link to create an account.
type Invite struct {
	ID        int64
	CreatedBy int64
	Inviter   string // the creator's nick
	CreatedAt time.Time
	ExpiresAt time.Time
	UsedBy    string // the nick it created, once used
	UsedAt    time.Time
	RevokedAt time.Time
}

// What an invite can be.
const (
	InviteOpen    = "open"
	InviteUsed    = "used"
	InviteRevoked = "revoked"
	InviteExpired = "expired"
)

// Status says whether the invite can still be used, and if not, why.
func (i Invite) Status(now time.Time) string {
	switch {
	case !i.UsedAt.IsZero():
		return InviteUsed
	case !i.RevokedAt.IsZero():
		return InviteRevoked
	case !now.Before(i.ExpiresAt):
		return InviteExpired
	}
	return InviteOpen
}

const inviteCols = "i.id, i.created_by, COALESCE(c.nick, ''), i.created_at, i.expires_at, COALESCE(u.nick, ''), i.used_at, i.revoked_at"
const inviteFrom = " FROM invites i LEFT JOIN users c ON c.id = i.created_by LEFT JOIN users u ON u.id = i.used_by"

func scanInvite(row scanner) (Invite, error) {
	var i Invite
	var created, expires int64
	var used, revoked sql.NullInt64
	err := row.Scan(&i.ID, &i.CreatedBy, &i.Inviter, &created, &expires, &i.UsedBy, &used, &revoked)
	if errors.Is(err, sql.ErrNoRows) {
		return Invite{}, ErrNotFound
	}
	i.CreatedAt, i.ExpiresAt = time.UnixMilli(created), time.UnixMilli(expires)
	i.UsedAt, i.RevokedAt = fromMS(used), fromMS(revoked)
	return i, err
}

// CreateInvite records an invite under the hash of its code. It uses one of
// the creator's invites, unless they're an admin.
func (s *Store) CreateInvite(ctx context.Context, codeHash []byte, by User, expires time.Time) (Invite, error) {
	var inv Invite
	err := s.tx(ctx, func(tx *sql.Tx) error {
		if !by.IsAdmin {
			res, err := tx.ExecContext(ctx, "UPDATE users SET invite_quota = invite_quota - 1 WHERE id = ? AND invite_quota > 0", by.ID)
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n == 0 {
				return ErrNoQuota
			}
		}
		var id int64
		err := tx.QueryRowContext(ctx, "INSERT INTO invites (code_hash, created_by, created_at, expires_at) VALUES (?, ?, ?, ?) RETURNING id",
			codeHash, by.ID, ms(s.now()), ms(expires)).Scan(&id)
		if err != nil {
			return err
		}
		inv, err = scanInvite(tx.QueryRowContext(ctx, "SELECT "+inviteCols+inviteFrom+" WHERE i.id = ?", id))
		return err
	})
	return inv, err
}

// InviteByCode returns the invite whose code hashes to codeHash, used or
// not, or ErrNotFound.
func (s *Store) InviteByCode(ctx context.Context, codeHash []byte) (Invite, error) {
	inv, err := scanInvite(s.r.QueryRowContext(ctx, "SELECT "+inviteCols+inviteFrom+" WHERE i.code_hash = ?", codeHash))
	return inv, err
}

// InvitesBy lists the invites an account created, newest first.
func (s *Store) InvitesBy(ctx context.Context, userID int64) ([]Invite, error) {
	rows, err := s.r.QueryContext(ctx, "SELECT "+inviteCols+inviteFrom+" WHERE i.created_by = ? ORDER BY i.created_at DESC, i.id DESC LIMIT 200", userID)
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

// RevokeInvite withdraws one of the account's unused invites, giving the
// invite back if it had used one. ErrNotFound if there's no such open
// invite.
func (s *Store) RevokeInvite(ctx context.Context, id int64, by User) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "UPDATE invites SET revoked_at = ? WHERE id = ? AND created_by = ? AND used_at IS NULL AND revoked_at IS NULL AND expires_at > ?",
			ms(s.now()), id, by.ID, ms(s.now()))
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		if by.IsAdmin {
			return nil
		}
		_, err = tx.ExecContext(ctx, "UPDATE users SET invite_quota = invite_quota + 1 WHERE id = ?", by.ID)
		return err
	})
}
