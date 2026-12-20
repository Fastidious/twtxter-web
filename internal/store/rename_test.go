package store

import (
	"context"
	"testing"
	"time"
)

// A feed that takes another nick takes those who call it by its own along,
// and leaves a name someone gave it.
func TestFeedTakesAnotherNick(t *testing.T) {
	s, ada, bob := twoUsers(t)
	ctx := context.Background()
	now := time.Now().Truncate(time.Second)
	const u = "https://zed.example/twtxt.txt"
	f, err := s.EnsureFeed(ctx, u, u, now)
	if err != nil {
		t.Fatal(err)
	}
	for id, nick := range map[int64]string{ada.ID: "zed", bob.ID: "uncle"} {
		if err := s.Subscribe(ctx, id, f.ID, nick, now); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct{ nick, ada, bob string }{
		{"zed", "zed", "uncle"},
		{"", "zed", "uncle"}, // no nick for a while: nothing else to call it
		{"zed", "zed", "uncle"},
		{"zedd", "", "uncle"},
		{"uncle", "", "uncle"},
		{"zed", "", ""}, // its own by then, so not bob's
	} {
		if _, err := s.ApplyFeed(ctx, f.ID, FeedMeta{Nick: c.nick}, nil, Fetched{At: now, Next: now}); err != nil {
			t.Fatal(err)
		}
		for id, want := range map[int64]string{ada.ID: c.ada, bob.ID: c.bob} {
			subs, err := s.Subscriptions(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			if got := subs[f.ID].Nick; got != want {
				t.Errorf("the feed is %q: user %d calls it %q, want %q", c.nick, id, got, want)
			}
		}
	}
}
