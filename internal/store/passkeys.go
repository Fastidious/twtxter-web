package store

import (
	"context"
	"errors"
)

// Passkey is a WebAuthn credential someone signs in with.
type Passkey struct {
	ID           int64
	UserID       int64
	CredentialID []byte
	Name         string
	Credential   []byte // go-webauthn's Credential, as JSON
	CreatedAt    int64
	UsedAt       int64
}

// ErrPasskeyExists: that credential is already someone's passkey.
var ErrPasskeyExists = errors.New("store: passkey already registered")

// PutPasskey records a new passkey, setting its ID.
func (s *Store) PutPasskey(ctx context.Context, p *Passkey) error {
	res, err := s.w.ExecContext(ctx, `INSERT INTO passkeys (user_id, credential_id, name, credential, created_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (credential_id) DO NOTHING`, p.UserID, p.CredentialID, p.Name, string(p.Credential), p.CreatedAt)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrPasskeyExists
	}
	p.ID, err = res.LastInsertId()
	return err
}

// Passkeys are a person's passkeys, oldest first.
func (s *Store) Passkeys(ctx context.Context, userID int64) ([]Passkey, error) {
	rows, err := s.r.QueryContext(ctx, "SELECT id, user_id, credential_id, name, credential, created_at, used_at FROM passkeys WHERE user_id = ? ORDER BY id", userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Passkey
	for rows.Next() {
		var p Passkey
		var cred string
		if err := rows.Scan(&p.ID, &p.UserID, &p.CredentialID, &p.Name, &cred, &p.CreatedAt, &p.UsedAt); err != nil {
			return nil, err
		}
		p.Credential = []byte(cred)
		out = append(out, p)
	}
	return out, rows.Err()
}

// UsePasskey stores a passkey's credential as it was after signing in
// (its sign count and flags move), and when.
func (s *Store) UsePasskey(ctx context.Context, credentialID, credential []byte, at int64) error {
	_, err := s.w.ExecContext(ctx, "UPDATE passkeys SET credential = ?, used_at = ? WHERE credential_id = ?", string(credential), at, credentialID)
	return err
}

// DeletePasskey removes one of a person's passkeys, or says ErrNotFound.
func (s *Store) DeletePasskey(ctx context.Context, userID, id int64) error {
	res, err := s.w.ExecContext(ctx, "DELETE FROM passkeys WHERE id = ? AND user_id = ?", id, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
