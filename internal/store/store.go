// Package store keeps the pod's state in SQLite: one writer, a pool of
// readers, and numbered migrations embedded in the binary.
package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"time"

	"git.mills.io/fastidious/twtxter/search"
	"modernc.org/sqlite" // the "sqlite" driver, pure Go
)

// twt_tags(text) is the #tags of a twt's text, as a JSON array of
// search.Tag keys, for the tags table's triggers.
func init() {
	sqlite.MustRegisterDeterministicScalarFunction("twt_tags", 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		var text string
		switch v := args[0].(type) {
		case string:
			text = v
		case []byte:
			text = string(v)
		}
		tags := search.TagsOf(text)
		if tags == nil {
			return "[]", nil
		}
		b, err := json.Marshal(tags)
		return string(b), err
	})
}

// Errors the store returns.
var (
	ErrNotFound      = errors.New("not found")
	ErrNickTaken     = errors.New("nick taken")
	ErrInviteInvalid = errors.New("invite not valid")
	ErrSetupDone     = errors.New("the pod already has an admin")
	ErrSetupToken    = errors.New("setup token not valid")
)

//go:embed migrations/*.sql
var migrationFS embed.FS

// Store is the pod's database.
type Store struct {
	w   *sql.DB // the one writer
	r   *sql.DB // readers, which WAL lets run beside it
	dir string
	now func() time.Time
}

// File is the database's name in the data directory.
const File = "pod.db"

// Open opens the database in dir, creating it, and migrates it to this
// build's schema, backing it up first if it holds anything.
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, err
	}
	dsn := "file:" + filepath.Join(dir, File) +
		"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)"
	w, err := sql.Open("sqlite", dsn+"&_txlock=immediate")
	if err != nil {
		return nil, err
	}
	w.SetMaxOpenConns(1)
	r, err := sql.Open("sqlite", dsn+"&_pragma=query_only(1)")
	if err != nil {
		w.Close()
		return nil, err
	}
	r.SetMaxOpenConns(max(4, runtime.NumCPU()))
	s := &Store{w: w, r: r, dir: dir, now: time.Now}
	if err := s.migrate(); err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

// Close closes the database.
func (s *Store) Close() error {
	return errors.Join(s.r.Close(), s.w.Close())
}

func migrations() ([]string, error) {
	names, err := fs.Glob(migrationFS, "migrations/*.sql")
	if err != nil {
		return nil, err
	}
	sort.Strings(names)
	return names, nil
}

// Version reports the database's schema version and this build's.
func (s *Store) Version(ctx context.Context) (have, want int, err error) {
	names, err := migrations()
	if err != nil {
		return 0, 0, err
	}
	err = s.w.QueryRowContext(ctx, "PRAGMA user_version").Scan(&have)
	return have, len(names), err
}

func (s *Store) migrate() error {
	ctx := context.Background()
	have, want, err := s.Version(ctx)
	if err != nil {
		return err
	}
	if have > want {
		return fmt.Errorf("the database is at schema %d, newer than this build of twtxterd knows (%d): run a newer build", have, want)
	}
	if have == want {
		return nil
	}
	if have > 0 {
		name := fmt.Sprintf("pod-schema%d-%s.db", have, s.now().UTC().Format("20060102-150405"))
		if err := s.Backup(ctx, filepath.Join(s.dir, "backups", name)); err != nil {
			return fmt.Errorf("backing up before migrating: %w", err)
		}
	}
	names, _ := migrations()
	for i := have; i < want; i++ {
		body, err := migrationFS.ReadFile(names[i])
		if err != nil {
			return err
		}
		err = s.tx(ctx, func(tx *sql.Tx) error {
			if _, err := tx.ExecContext(ctx, string(body)); err != nil {
				return err
			}
			_, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", i+1))
			return err
		})
		if err != nil {
			return fmt.Errorf("%s: %w", filepath.Base(names[i]), err)
		}
	}
	return nil
}

// Backup writes a consistent copy of the database to path, which must not
// exist yet. The pod keeps running meanwhile.
func (s *Store) Backup(ctx context.Context, path string) error {
	if _, err := os.Stat(path); err == nil {
		return fmt.Errorf("%s already exists", path)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	_, err := s.w.ExecContext(ctx, "VACUUM INTO ?", path)
	return err
}

// tx runs fn in a write transaction, committing if it returns nil.
func (s *Store) tx(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

func ms(t time.Time) int64 { return t.UnixMilli() }

func fromMS(v sql.NullInt64) time.Time {
	if !v.Valid {
		return time.Time{}
	}
	return time.UnixMilli(v.Int64)
}

// KV returns a value of the pod's own state, or ErrNotFound.
func (s *Store) KV(ctx context.Context, key string) ([]byte, error) {
	var v []byte
	err := s.r.QueryRowContext(ctx, "SELECT value FROM pod_kv WHERE key = ?", key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return v, err
}

// SetKV stores a value of the pod's own state.
func (s *Store) SetKV(ctx context.Context, key string, value []byte) error {
	_, err := s.w.ExecContext(ctx, "INSERT INTO pod_kv (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value", key, value)
	return err
}
