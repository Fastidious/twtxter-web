package store

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

// followersOf says who follows a person: "zed" when confirmed, "zed?"
// when not, with a "!" for the new ones.
func followersOf(t *testing.T, s *Store, userID int64) string {
	t.Helper()
	fs, err := s.Followers(context.Background(), userID)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, f := range fs {
		n := f.Nick
		if !f.Confirmed {
			n += "?"
		}
		if f.New {
			n += "!"
		}
		out = append(out, n)
	}
	return strings.Join(out, " ")
}

func TestFollowers(t *testing.T) {
	s, ada, bob := twoUsers(t)
	ctx := context.Background()
	now := time.Now().Truncate(time.Second)
	const adaURL, zedURL = "https://pod.test/~ada/twtxt.txt", "https://zed.example/twtxt.txt"
	ensure := func(url string) Feed {
		t.Helper()
		f, err := s.EnsureFeed(ctx, url, url, now)
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	apply := func(f Feed, nick string, follows ...string) []int64 {
		t.Helper()
		m := FeedMeta{Nick: nick}
		for _, u := range follows {
			m.Follows = append(m.Follows, Follow{Nick: "x", URL: u, Norm: u})
		}
		a, err := s.ApplyFeed(ctx, f.ID, m, nil, Fetched{At: now, Next: now})
		if err != nil {
			t.Fatal(err)
		}
		return a.Followed
	}
	want := func(what, list string) {
		t.Helper()
		if got := followersOf(t, s, ada.ID); got != list {
			t.Errorf("%s: %q, want %q", what, got, list)
		}
	}
	add := func(norm, nick string) bool {
		t.Helper()
		ok, err := s.AddFollower(ctx, ada.ID, norm, norm, nick, false, now)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	sweep := func() {
		t.Helper()
		if _, err := s.SweepFollowers(ctx, now); err != nil {
			t.Fatal(err)
		}
	}

	// A "# follow" line is a follower, news once.
	zed := ensure(zedURL)
	if got := apply(zed, "zed", adaURL, "https://other.example/twtxt.txt"); fmt.Sprint(got) != fmt.Sprint([]int64{ada.ID}) {
		t.Errorf("followed: %v", got)
	}
	want("a follow line", "zed!")
	if got := apply(zed, "zed", adaURL); len(got) != 0 {
		t.Errorf("the same line again changed %v", got)
	}
	if err := s.FollowersSeen(ctx, ada.ID, now); err != nil {
		t.Fatal(err)
	}
	want("once seen", "zed")
	if got := followersOf(t, s, bob.ID); got != "" {
		t.Errorf("bob's followers: %q", got)
	}

	since := func(what string, at int64) {
		t.Helper()
		fs, err := s.Followers(ctx, ada.ID)
		if err != nil || len(fs) == 0 {
			t.Fatalf("%s: %v %v", what, fs, err)
		}
		if fs[0].Since != at {
			t.Errorf("%s: since %d, want %d", what, fs[0].Since, at)
		}
	}

	// Taken out, they left; back, they aren't new, but follow since now.
	if got := apply(zed, "zed"); len(got) != 1 {
		t.Errorf("a line taken out changed %v", got)
	}
	want("a line taken out", "")
	now = now.Add(time.Minute)
	apply(zed, "zed", adaURL)
	want("the line back", "zed")
	since("the line back", ms(now))

	// Hiding their follows: their requests bring them back, unconfirmed.
	apply(zed, "zed")
	if known, changed, err := s.SawFollower(ctx, ada.ID, zedURL, now); !known || !changed || err != nil {
		t.Errorf("a request after the line went: %v %v %v", known, changed, err)
	}
	want("named by requests alone", "zed?")
	now = now.Add(FollowerLasts - time.Hour)
	sweep()
	want("not long enough ago", "zed?")
	now = now.Add(2 * time.Hour)
	sweep()
	want("no request in a month", "")
	if known, changed, _ := s.SawFollower(ctx, ada.ID, zedURL, now); !known || !changed {
		t.Error("they came back, and the pod didn't know them")
	}
	want("back after a month", "zed?")
	since("back after a month", ms(now))

	// A year after they left, they're forgotten.
	now = now.Add(FollowerLasts + time.Hour)
	sweep()
	now = now.Add(FollowerMemory + time.Hour)
	sweep()
	if known, _, _ := s.SawFollower(ctx, ada.ID, zedURL, now); known {
		t.Error("remembered for longer than a year")
	}

	// A feed gone for a month follows no one, whatever requests say; back,
	// and fetched whole, it does again.
	apply(zed, "zed", adaURL)
	first := ms(now)
	if err := s.FetchFailed(ctx, zed.ID, "gone", "404", now, now); err != nil {
		t.Fatal(err)
	}
	sweep()
	want("gone just now", "zed!")
	now = now.Add(FollowerLasts + time.Hour)
	sweep()
	want("gone for a month", "")
	if _, changed, _ := s.SawFollower(ctx, ada.ID, zedURL, now); changed {
		t.Error("a request brought back one whose feed is gone")
	}
	if st, _ := s.StatsOf(ctx, mustFeed(t, s, ada.ID), 0); st.Followers != 0 {
		t.Errorf("counted %d followers, want none", st.Followers)
	}
	apply(zed, "zed", adaURL)
	want("the feed back", "zed!")
	since("the feed back", first)

	// In a quiet week they're old news, since no one knows when.
	if err := s.QuietFollowers(ctx, ada.ID, now.Add(FollowersQuiet)); err != nil {
		t.Fatal(err)
	}
	if !add("https://quiet.example/twtxt.txt", "quiet") {
		t.Error("not added")
	}
	want("in a quiet week", "zed! quiet?")
	now = now.Add(FollowersQuiet + time.Minute)
	add("https://loud.example/twtxt.txt", "loud")
	want("after it", "loud?! zed! quiet?")
	fs, _ := s.Followers(ctx, ada.ID)
	if fs[0].Since != ms(now) || fs[2].Since != 0 {
		t.Errorf("since: %+v", fs)
	}

	// Made-up followers stop at a limit; confirmed ones don't.
	if _, err := s.w.Exec("DELETE FROM followers"); err != nil {
		t.Fatal(err)
	}
	for i := range MaxUnconfirmed {
		add(fmt.Sprintf("https://%d.example/twtxt.txt", i), "x")
	}
	if add("https://one-more.example/twtxt.txt", "x") {
		t.Error("added past the limit")
	}
	apply(zed, "zed", adaURL)
	if fs, _ := s.Followers(ctx, ada.ID); len(fs) != MaxUnconfirmed+1 {
		t.Errorf("%d followers", len(fs))
	}
}

func mustFeed(t *testing.T, s *Store, userID int64) Feed {
	t.Helper()
	f, err := s.LocalFeed(context.Background(), userID)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// A follower is their feed, whatever address it's known by, and goes with
// an account that's deleted.
func TestFollowersMove(t *testing.T) {
	s, ada, bob := twoUsers(t)
	ctx := context.Background()
	now := time.Now().Truncate(time.Second)
	follow := func(url string, norm string) Feed {
		t.Helper()
		f, err := s.EnsureFeed(ctx, url, url, now)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.ApplyFeed(ctx, f.ID, FeedMeta{Nick: "dw", Follows: []Follow{{URL: norm, Norm: norm}}}, nil, Fetched{At: now, Next: now}); err != nil {
			t.Fatal(err)
		}
		return f
	}
	adaURL := "https://pod.test/~ada/twtxt.txt"
	front, own := follow("https://dw.example", adaURL), follow("https://dw.example/twtxt.txt", adaURL)
	if got := followersOf(t, s, ada.ID); got != "dw! dw!" {
		t.Fatalf("two addresses: %q", got)
	}
	if _, err := s.MergeFeed(ctx, front.ID, own.ID); err != nil {
		t.Fatal(err)
	}
	fs, _ := s.Followers(ctx, ada.ID)
	if len(fs) != 1 || fs[0].URL != own.URL || fs[0].FeedID != own.ID {
		t.Errorf("merged: %+v", fs)
	}

	// Bob, before his feed moved here, followed ada from elsewhere: he's
	// the same follower at his new address, and never his own.
	const old = "https://bob.example/twtxt.txt"
	follow(old, adaURL)
	bobFeed := mustFeed(t, s, bob.ID)
	if _, err := s.AddFollower(ctx, bob.ID, old, old, "bob", false, now); err != nil {
		t.Fatal(err)
	}
	if err := s.AddAlias(ctx, bobFeed.ID, old, old); err != nil {
		t.Fatal(err)
	}
	if got := followersOf(t, s, bob.ID); got != "" {
		t.Errorf("bob follows himself: %q", got)
	}
	fs, _ = s.Followers(ctx, ada.ID)
	if len(fs) != 2 || fs[0].FeedID != bobFeed.ID && fs[1].FeedID != bobFeed.ID {
		t.Errorf("after bob moved here: %+v", fs)
	}

	// Feeds that named an address before it was ada's: old news.
	const custom = "https://ada.example/twtxt.txt"
	follow("https://early.example/twtxt.txt", custom)
	if err := s.AddAlias(ctx, mustFeed(t, s, ada.ID).ID, custom, custom); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SweepFollowers(ctx, now); err != nil {
		t.Fatal(err)
	}
	fs, _ = s.Followers(ctx, ada.ID)
	early := false
	for _, f := range fs {
		if f.URL == "https://early.example/twtxt.txt" {
			early = f.Confirmed && !f.New && f.Since == 0
		}
	}
	if !early {
		t.Errorf("a follower of the new address: %+v", fs)
	}

	if _, err := s.DeleteUser(ctx, bob.ID); err != nil {
		t.Fatal(err)
	}
	fs, _ = s.Followers(ctx, ada.ID)
	for _, f := range fs {
		if strings.Contains(f.URL, "bob") {
			t.Errorf("a deleted account still follows: %+v", f)
		}
	}
}

// Followers the pod knew of before the upgrade are there after it, as old
// news.
func TestFollowersMigration(t *testing.T) {
	s, ada, _ := twoUsers(t)
	ctx := context.Background()
	now := time.Now()
	f, err := s.EnsureFeed(ctx, "https://zed.example/twtxt.txt", "https://zed.example/twtxt.txt", now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApplyFeed(ctx, f.ID, FeedMeta{Nick: "zed", Follows: []Follow{{URL: "https://pod.test/~ada/twtxt.txt", Norm: "https://pod.test/~ada/twtxt.txt"}}},
		nil, Fetched{At: now, Next: now}); err != nil {
		t.Fatal(err)
	}
	up, err := migrationFS.ReadFile("migrations/0016_followers.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.w.Exec("DROP TABLE followers; ALTER TABLE users DROP COLUMN followers_quiet_until;" + string(up)); err != nil {
		t.Fatal(err)
	}
	if got := followersOf(t, s, ada.ID); got != "zed" {
		t.Errorf("after the upgrade: %q", got)
	}
	if ok, err := s.AddFollower(ctx, ada.ID, "https://a.example/twtxt.txt", "https://a.example/twtxt.txt", "a", false, now); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if got := followersOf(t, s, ada.ID); got != "a? zed" {
		t.Errorf("in the week after it: %q", got)
	}
}

// A feed speaks to the people here when it mentions one of them, at any of
// their addresses, or answers a twt of theirs.
func TestSpeaksHere(t *testing.T) {
	s, ada, _ := twoUsers(t)
	ctx := context.Background()
	now := time.Now().Truncate(time.Second)
	own, zed := mustFeed(t, s, ada.ID), "https://zed.example/twtxt.txt"
	if err := s.AddAlias(ctx, own.ID, "https://ada.example/twtxt.txt", "https://ada.example/twtxt.txt"); err != nil {
		t.Fatal(err)
	}
	other, err := s.EnsureFeed(ctx, zed, zed, now)
	if err != nil {
		t.Fatal(err)
	}
	for id, hash := range map[int64]string{own.ID: "adaown", other.ID: "zedown"} {
		if _, err := s.ApplyFeed(ctx, id, FeedMeta{}, []NewTwt{newTwt(hash, now, "hello", "")}, Fetched{At: now, Next: now}); err != nil {
			t.Fatal(err)
		}
	}
	for what, c := range map[string]struct {
		twt  NewTwt
		want bool
	}{
		"to no one":          {newTwt("a", now, "hi", ""), false},
		"mentions her":       {newTwt("b", now, "hi", "", zed, "https://pod.test/~ada/twtxt.txt"), true},
		"at another address": {newTwt("c", now, "hi", "", "https://ada.example/twtxt.txt"), true},
		"mentions another":   {newTwt("d", now, "hi", "", zed), false},
		"answers her":        {newTwt("e", now, "hi", "adaown"), true},
		"answers another":    {newTwt("f", now, "hi", "zedown"), false},
		"answers the unseen": {newTwt("g", now, "hi", "nothere"), false},
	} {
		if got, err := s.SpeaksHere(ctx, []NewTwt{newTwt("x", now, "first", ""), c.twt}); err != nil || got != c.want {
			t.Errorf("%s: %v, %v; want %v", what, got, err, c.want)
		}
	}
	if got, err := s.SpeaksHere(ctx, nil); err != nil || got {
		t.Errorf("an empty feed: %v, %v", got, err)
	}
}
