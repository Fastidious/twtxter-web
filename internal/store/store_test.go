package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func open(t *testing.T, dir string) *Store {
	t.Helper()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestSchemaAndBackup(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	ctx := context.Background()
	have, want, err := s.Version(ctx)
	if err != nil || have != want || want < 1 {
		t.Fatalf("version %d/%d %v", have, want, err)
	}
	out := filepath.Join(t.TempDir(), "copy.db")
	if err := s.Backup(ctx, out); err != nil {
		t.Fatal(err)
	}
	if err := s.Backup(ctx, out); err == nil {
		t.Error("backup over an existing file")
	}
	if st, err := os.Stat(out); err != nil || st.Size() == 0 {
		t.Errorf("backup file: %v", err)
	}
	// A database from a newer build is refused, not touched.
	if _, err := s.w.Exec("PRAGMA user_version = 99"); err != nil {
		t.Fatal(err)
	}
	s.Close()
	if _, err := Open(dir); err == nil {
		t.Error("opened a database with a newer schema")
	}
}

func TestInvites(t *testing.T) {
	s := open(t, t.TempDir())
	ctx := context.Background()
	now := time.Now()
	s.now = func() time.Time { return now }
	if err := s.SetKV(ctx, SetupTokenKey, []byte("tok")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Setup(ctx, []byte("bad"), "ada", "h"); !errors.Is(err, ErrSetupToken) {
		t.Fatalf("setup with a wrong token: %v", err)
	}
	ada, err := s.Setup(ctx, []byte("tok"), "ada", "h")
	if err != nil || !ada.IsAdmin {
		t.Fatalf("setup: %+v %v", ada, err)
	}
	if _, err := s.KV(ctx, SetupTokenKey); !errors.Is(err, ErrNotFound) {
		t.Error("setup token not spent")
	}

	inv, err := s.CreateInvite(ctx, []byte("code"), ada, now.Add(time.Hour))
	if err != nil || inv.Inviter != "ada" || inv.Status(now) != InviteOpen {
		t.Fatalf("invite: %+v %v", inv, err)
	}
	if _, err := s.Join(ctx, []byte("code"), "ada", "h"); !errors.Is(err, ErrNickTaken) {
		t.Errorf("join with a taken nick: %v", err)
	}
	// The failed join didn't spend the invite.
	bob, err := s.Join(ctx, []byte("code"), "bob", "h")
	if err != nil || bob.InvitedBy != ada.ID {
		t.Fatalf("join: %+v %v", bob, err)
	}
	if _, err := s.Join(ctx, []byte("code"), "carol", "h"); !errors.Is(err, ErrInviteInvalid) {
		t.Errorf("join twice: %v", err)
	}
	// Expired.
	if _, err := s.CreateInvite(ctx, []byte("late"), ada, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	s.now = func() time.Time { return now.Add(2 * time.Minute) }
	if _, err := s.Join(ctx, []byte("late"), "carol", "h"); !errors.Is(err, ErrInviteInvalid) {
		t.Errorf("join with an expired invite: %v", err)
	}
	if err := s.RevokeInvite(ctx, inv.ID, ada); !errors.Is(err, ErrNotFound) {
		t.Errorf("revoking a used invite: %v", err)
	}
}

func TestSessions(t *testing.T) {
	s := open(t, t.TempDir())
	ctx := context.Background()
	now := time.Now()
	s.now = func() time.Time { return now }
	_ = s.SetKV(ctx, SetupTokenKey, []byte("t"))
	ada, _ := s.Setup(ctx, []byte("t"), "ada", "h")
	if err := s.CreateSession(ctx, []byte("s1"), ada.ID, now.Add(time.Hour), "ua", "1.2.3.4"); err != nil {
		t.Fatal(err)
	}
	_ = s.CreateSession(ctx, []byte("s2"), ada.ID, now.Add(time.Hour), "ua", "1.2.3.4")
	if u, _, err := s.SessionUser(ctx, []byte("s1")); err != nil || u.Nick != "ada" {
		t.Fatalf("session user: %+v %v", u, err)
	}
	if n, _ := s.DeleteSessions(ctx, ada.ID, []byte("s1")); n != 1 {
		t.Errorf("signed out %d others, want 1", n)
	}
	s.now = func() time.Time { return now.Add(2 * time.Hour) }
	if _, _, err := s.SessionUser(ctx, []byte("s1")); !errors.Is(err, ErrNotFound) {
		t.Errorf("expired session: %v", err)
	}
	if n, _ := s.PruneSessions(ctx); n != 1 {
		t.Errorf("pruned %d, want 1", n)
	}
}
