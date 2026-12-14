package store

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// twoUsers is a store with ada and bob, each with a local feed.
func twoUsers(t *testing.T) (*Store, User, User) {
	t.Helper()
	s := open(t, t.TempDir())
	ctx := context.Background()
	if err := s.SetKV(ctx, SetupTokenKey, []byte("tok")); err != nil {
		t.Fatal(err)
	}
	ada, err := s.Setup(ctx, []byte("tok"), "ada", "h")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateInvite(ctx, []byte("code"), ada, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	bob, err := s.Join(ctx, []byte("code"), "bob", "h")
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range []User{ada, bob} {
		url := "https://pod.test/~" + u.Nick + "/twtxt.txt"
		if _, err := s.EnsureLocalFeed(ctx, u.ID, url, url, u.Nick, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	return s, ada, bob
}

func newTwt(hash string, at time.Time, text, parent string, mentions ...string) NewTwt {
	return NewTwt{Hash: hash, Version: 1, Created: at, TsRaw: at.Format(time.RFC3339), Text: text, Parent: parent, Mentions: mentions}
}

func (s *Store) unreadHashes(t *testing.T, userID int64) map[string]bool {
	t.Helper()
	rows, err := s.r.Query("SELECT t.hash FROM unread x JOIN twts t ON t.id = x.twt_id WHERE x.user_id = ?", userID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var h string
		rows.Scan(&h)
		out[h] = true
	}
	return out
}

func keys(m map[string]bool) string { return fmt.Sprint(m) }

// What's unread is what reached someone after they were there to see it:
// a feed's history arrives read, but for recent mentions and replies.
func TestUnread(t *testing.T) {
	s, ada, bob := twoUsers(t)
	ctx := context.Background()
	now := time.Now().Truncate(time.Second)
	f, err := s.EnsureFeed(ctx, "https://zed.example/twtxt.txt", "https://zed.example/twtxt.txt", now)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Subscribe(ctx, ada.ID, f.ID, "zed", now); err != nil {
		t.Fatal(err)
	}
	adaURL := "https://pod.test/~ada/twtxt.txt"
	bobURL := "https://pod.test/~bob/twtxt.txt"
	var feed []NewTwt // a fetch is the whole feed
	apply := func(first bool, twts ...NewTwt) Applied {
		t.Helper()
		feed = append(feed, twts...)
		a, err := s.ApplyFeed(ctx, f.ID, FeedMeta{Nick: "zed"}, feed, Fetched{At: now, Next: now.Add(time.Hour), First: first})
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	// Ada's own twt, for zed to answer.
	own, _ := s.LocalFeed(ctx, ada.ID)
	if _, err := s.ApplyFeed(ctx, own.ID, FeedMeta{Nick: "ada"}, []NewTwt{newTwt("adaown", now.Add(-30*24*time.Hour), "hello", "")},
		Fetched{At: now, Next: now}); err != nil {
		t.Fatal(err)
	}

	old, recent := now.Add(-30*24*time.Hour), now.Add(-time.Hour)
	apply(true,
		newTwt("old", old, "an old twt", ""),
		newTwt("oldmention", old, "@ada long ago", "", adaURL),
		newTwt("recentmention", recent, "@ada lately", "", adaURL),
		newTwt("recentreply", recent, "(#adaown) a reply", "adaown"),
		newTwt("bobmention", recent, "@bob lately", "", bobURL),
	)
	got := s.unreadHashes(t, ada.ID)
	if len(got) != 2 || !got["recentmention"] || !got["recentreply"] {
		t.Errorf("ada after the first fetch: %s, want the recent mention and reply", keys(got))
	}
	// Bob doesn't follow zed, but a recent mention reaches him anyway; and
	// ada's twt, in the Pod view.
	if got := s.unreadHashes(t, bob.ID); len(got) != 2 || !got["bobmention"] || !got["adaown"] {
		t.Errorf("bob after the first fetch: %s", keys(got))
	}

	// Later fetches are news for followers.
	apply(false, newTwt("news", now, "something new", ""))
	if got := s.unreadHashes(t, ada.ID); !got["news"] {
		t.Errorf("a new twt isn't unread for its follower: %s", keys(got))
	}
	if got := s.unreadHashes(t, bob.ID); got["news"] {
		t.Error("a new twt is unread for someone who doesn't follow it")
	}
	n, err := s.Unread(ctx, List{UserID: ada.ID, View: "timeline"})
	if err != nil || n != 3 {
		t.Errorf("ada's timeline unread = %d %v, want 3", n, err)
	}
	if n, _ := s.Unread(ctx, List{UserID: ada.ID, View: "mentions"}); n != 2 {
		t.Errorf("ada's mentions unread = %d, want 2", n)
	}

	// Reading, unreading, and marking a view read.
	changed, err := s.SetRead(ctx, ada.ID, []string{"news", "old"}, true)
	if err != nil || len(changed) != 1 || changed[0] != "news" {
		t.Errorf("read news and old: %v %v, want only news to change", changed, err)
	}
	if changed, _ := s.SetRead(ctx, ada.ID, []string{"old"}, false); len(changed) != 1 {
		t.Errorf("unread old: %v", changed)
	}
	marked, err := s.MarkListRead(ctx, List{UserID: ada.ID, View: "mentions"})
	if err != nil || len(marked) != 2 {
		t.Errorf("mark mentions read: %v %v", marked, err)
	}
	if got := s.unreadHashes(t, ada.ID); len(got) != 1 || !got["old"] {
		t.Errorf("after marking mentions read: %s", keys(got))
	}

	// Unfollowing drops what was news, but not mentions.
	apply(false, newTwt("news2", now.Add(time.Second), "more", ""), newTwt("mention2", now.Add(time.Second), "@ada again", "", adaURL))
	if err := s.Unsubscribe(ctx, ada.ID, f.ID); err != nil {
		t.Fatal(err)
	}
	if got := s.unreadHashes(t, ada.ID); len(got) != 1 || !got["mention2"] {
		t.Errorf("after unfollowing: %s, want only the mention", keys(got))
	}

	// Marks: read is "not unread".
	tw, _ := s.TwtByHash(ctx, "mention2")
	tw2, _ := s.TwtByHash(ctx, "news2")
	m, err := s.MarksOf(ctx, ada.ID, []int64{tw.ID, tw2.ID})
	if err != nil || m.Read[tw.ID] || !m.Read[tw2.ID] {
		t.Errorf("marks: %+v %v", m, err)
	}
}

// Replies find their conversation's root whichever order they arrive in,
// and twts that leave a feed stop being shown.
func TestRootsAndPresence(t *testing.T) {
	s, ada, _ := twoUsers(t)
	ctx := context.Background()
	now := time.Now().Truncate(time.Second)
	f, _ := s.EnsureFeed(ctx, "https://zed.example/twtxt.txt", "https://zed.example/twtxt.txt", now)
	g, _ := s.EnsureFeed(ctx, "https://yan.example/twtxt.txt", "https://yan.example/twtxt.txt", now)
	for _, id := range []int64{f.ID, g.ID} {
		s.Subscribe(ctx, ada.ID, id, "", now)
	}
	at := func(m int) time.Time { return now.Add(time.Duration(m) * time.Minute) }
	fetched := Fetched{At: now, Next: now}
	b := newTwt("b", at(2), "(#a) bananas", "a", "https://xi.example/twtxt.txt")
	// The reply to the reply arrives first, from another feed.
	if _, err := s.ApplyFeed(ctx, g.ID, FeedMeta{}, []NewTwt{newTwt("c", at(3), "(#b) c", "b")}, fetched); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApplyFeed(ctx, f.ID, FeedMeta{}, []NewTwt{
		b,
		newTwt("a", at(1), "a", ""),
	}, fetched); err != nil {
		t.Fatal(err)
	}
	for _, h := range []string{"a", "b", "c"} {
		tw, err := s.TwtByHash(ctx, h)
		if err != nil || tw.Root != "a" {
			t.Errorf("%s: root %q %v, want a", h, tw.Root, err)
		}
	}
	th, _ := s.Thread(ctx, "a", ada.ID)
	if len(th) != 3 {
		t.Errorf("thread has %d twts", len(th))
	}
	rc, _ := s.ReplyCounts(ctx, []string{"a", "b", "c"})
	if rc["a"] != 2 || rc["b"] != 1 || rc["c"] != 0 {
		t.Errorf("reply counts %v", rc)
	}

	// b is deleted from its feed: not shown, nor what it said kept, but its
	// hash still threads.
	rows := func(q string) (n int) {
		t.Helper()
		if err := s.r.QueryRowContext(ctx, "SELECT count(*) FROM "+q).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	const words, mentions = "twts_fts WHERE twts_fts MATCH 'bananas'", "mentions WHERE norm = 'https://xi.example/twtxt.txt'"
	if rows(words) != 1 || rows(mentions) != 1 {
		t.Fatalf("b before it goes: %d in the search index, %d mentions", rows(words), rows(mentions))
	}
	a, err := s.ApplyFeed(ctx, f.ID, FeedMeta{}, []NewTwt{newTwt("a", at(1), "a", "")}, fetched)
	if err != nil || len(a.Gone) != 1 || len(a.New) != 0 {
		t.Fatalf("refetch without b: %+v %v", a, err)
	}
	ts, _, _ := s.Twts(ctx, List{UserID: ada.ID, View: "timeline"})
	for _, tw := range ts {
		if tw.Hash == "b" {
			t.Error("a twt gone from its feed is still in the timeline")
		}
	}
	gone := func(when string) {
		t.Helper()
		if tw, err := s.TwtByHash(ctx, "b"); err != nil || tw.Present || tw.Text != "" || tw.Root != "a" {
			t.Errorf("%s: %+v %v, want its place in the conversation alone", when, tw, err)
		}
		if rows(words) != 0 || rows(mentions) != 0 {
			t.Errorf("%s: %d in the search index, %d mentions", when, rows(words), rows(mentions))
		}
	}
	gone("b deleted")
	if _, err := s.ApplyFeed(ctx, g.ID, FeedMeta{}, []NewTwt{newTwt("c", at(3), "(#b) c", "b"), newTwt("d", at(4), "(#b) d", "b")}, fetched); err != nil {
		t.Fatal(err)
	}
	if tw, err := s.TwtByHash(ctx, "d"); err != nil || tw.Root != "a" {
		t.Errorf("a reply to the deleted twt: root %q %v, want a", tw.Root, err)
	}
	// And it comes back, whole and no news.
	a, _ = s.ApplyFeed(ctx, f.ID, FeedMeta{}, []NewTwt{newTwt("a", at(1), "a", ""), b}, fetched)
	if ts, _, _ := s.Twts(ctx, List{UserID: ada.ID, View: "timeline"}); len(ts) != 4 || len(a.New) != 0 {
		t.Errorf("after b came back: %d twts, %d new", len(ts), len(a.New))
	}
	if tw, err := s.TwtByHash(ctx, "b"); err != nil || !tw.Present || tw.Text != b.Text || rows(words) != 1 || rows(mentions) != 1 {
		t.Errorf("b back: %+v %v, %d in the search index, %d mentions", tw, err, rows(words), rows(mentions))
	}

	// Twts deleted while the pod still kept their text lose it as it
	// upgrades; the others keep theirs.
	if _, err := s.w.ExecContext(ctx, "UPDATE twts SET present = 0 WHERE hash = 'b'"); err != nil {
		t.Fatal(err)
	}
	up, err := migrationFS.ReadFile("migrations/0014_gone_twts.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.w.ExecContext(ctx, string(up)); err != nil {
		t.Fatal(err)
	}
	gone("b after the upgrade")
	if tw, err := s.TwtByHash(ctx, "a"); err != nil || tw.Text != "a" {
		t.Errorf("a after the upgrade: %+v %v", tw, err)
	}
}

// Copies hold the same twts hash for hash. Merging one into another
// leaves it the followers, mutes and marks, and the address: following
// or mentioning that reaches the copy kept, until a feed here takes the
// address as its own.
func TestMergeFeed(t *testing.T) {
	s, ada, bob := twoUsers(t)
	ctx := context.Background()
	now := time.Now().Truncate(time.Second)
	ensure := func(url string) Feed {
		t.Helper()
		f, err := s.EnsureFeed(ctx, url, url, now)
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	apply := func(f Feed, twts ...NewTwt) {
		t.Helper()
		if _, err := s.ApplyFeed(ctx, f.ID, FeedMeta{HashURL: "https://dw.example/twtxt.txt", Nick: "dw"}, twts,
			Fetched{At: now, Next: now, First: true}); err != nil {
			t.Fatal(err)
		}
	}
	one, two := newTwt("aaaa", now.Add(-time.Hour), "one", ""), newTwt("bbbb", now, "two", "")
	front, own, other := ensure("https://dw.example"), ensure("https://dw.example/twtxt.txt"), ensure("https://other.example/twtxt.txt")
	apply(front, one, two)
	apply(own, one, two)
	apply(other, one, newTwt("cccc", now, "not dw", ""))
	if c, err := s.Copies(ctx, own.ID); err != nil || len(c) != 1 || c[0].ID != front.ID {
		t.Fatalf("copies of dw: %+v, %v; want the front address alone", c, err)
	}
	if c, err := s.Copies(ctx, other.ID); err != nil || len(c) != 0 {
		t.Fatalf("copies of a feed sharing one twt: %+v, %v", c, err)
	}

	for _, sub := range []struct {
		user int64
		feed Feed
		nick string
	}{{ada.ID, front, "dw"}, {ada.ID, own, ""}, {bob.ID, front, ""}} {
		if err := s.Subscribe(ctx, sub.user, sub.feed.ID, sub.nick, now); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SetMute(ctx, bob.ID, front.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := s.SetBookmark(ctx, ada.ID, "aaaa", true, now); err != nil { // the front's twt, the first the pod had
		t.Fatal(err)
	}
	if _, err := s.w.Exec("INSERT INTO unread (user_id, twt_id) SELECT ?, id FROM twts WHERE feed_id = ? AND hash = 'bbbb'", bob.ID, front.ID); err != nil {
		t.Fatal(err)
	}

	merged, err := s.MergeFeed(ctx, front.ID, own.ID)
	if err != nil {
		t.Fatal(err)
	}
	if want := []Merged{{ada.ID, "dw", true}, {bob.ID, "", false}}; fmt.Sprint(merged) != fmt.Sprint(want) {
		t.Errorf("merged %+v, want %+v", merged, want)
	}
	if _, err := s.FeedByID(ctx, front.ID); err != ErrNotFound {
		t.Errorf("the merged feed: %v", err)
	}
	if subs, _ := s.Subscriptions(ctx, bob.ID); subs[own.ID].Kind != "follow" {
		t.Errorf("bob's subscriptions: %+v", subs)
	}
	if m, _ := s.Muters(ctx, own.ID); !m[bob.ID] {
		t.Error("bob's mute didn't carry over")
	}
	if got := s.unreadHashes(t, bob.ID); len(got) != 1 || !got["bbbb"] {
		t.Errorf("bob's unread: %s", keys(got))
	}
	var bookmarked int64
	if err := s.r.QueryRow("SELECT t.feed_id FROM bookmarks b JOIN twts t ON t.id = b.twt_id WHERE b.user_id = ?", ada.ID).Scan(&bookmarked); err != nil || bookmarked != own.ID {
		t.Errorf("ada's bookmark: feed %d, %v", bookmarked, err)
	}
	if f := ensure("https://dw.example"); f.ID != own.ID {
		t.Errorf("following the front address: feed %d, want %d", f.ID, own.ID)
	}
	if users, err := s.MentionedUsers(ctx, []string{"https://dw.example"}); err != nil || len(users) != 0 {
		t.Errorf("a mention of a fetched feed's other address: %v, %v", users, err)
	}
	if again, err := s.MergeFeed(ctx, front.ID, own.ID); err != nil || len(again) != 0 {
		t.Errorf("merging a feed that's gone: %v, %v", again, err)
	}

	local, err := s.LocalFeed(ctx, ada.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddAlias(ctx, local.ID, "https://dw.example", "https://dw.example"); err != nil {
		t.Fatalf("ada taking the address: %v", err)
	}
	if f, err := s.FeedByNorm(ctx, "https://dw.example"); err != nil || f.ID != local.ID {
		t.Errorf("the address after ada took it: feed %d, %v", f.ID, err)
	}
	if users, err := s.MentionedUsers(ctx, []string{"https://dw.example"}); err != nil || len(users) != 1 || users[0] != ada.ID {
		t.Errorf("a mention of ada's address: %v, %v", users, err)
	}
}
