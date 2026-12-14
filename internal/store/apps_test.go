package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestPruneApps(t *testing.T) {
	s := open(t, t.TempDir())
	ctx := context.Background()
	now := time.Now()
	s.now = func() time.Time { return now }
	_ = s.SetKV(ctx, SetupTokenKey, []byte("t"))
	ada, _ := s.Setup(ctx, []byte("t"), "ada", "h")
	used, err := s.CreateApp(ctx, ada.ID, []byte("a1"), "used", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateApp(ctx, ada.ID, []byte("a2"), "never picked up", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateApp(ctx, 99, []byte("a3"), "nobody's", ""); !errors.Is(err, ErrNotFound) {
		t.Errorf("an app for nobody: %v", err)
	}
	_ = s.TouchApp(ctx, used.ID, "1.2.3.4")

	for _, c := range []struct {
		after time.Duration
		left  int
	}{{30 * time.Minute, 2}, {2 * time.Hour, 1}, {AppIdle - time.Hour, 1}, {AppIdle, 0}} {
		s.now = func() time.Time { return now.Add(c.after) }
		if _, err := s.PruneApps(ctx); err != nil {
			t.Fatal(err)
		}
		if apps, _ := s.Apps(ctx, ada.ID); len(apps) != c.left {
			t.Errorf("after %v: %d apps, want %d", c.after, len(apps), c.left)
		}
	}
}
