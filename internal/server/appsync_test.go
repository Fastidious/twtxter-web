package server

import (
	"bufio"
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"git.mills.io/fastidious/twtxter-web/internal/api"
)

// replica is what a connected app keeps of the pod.
type replica struct {
	app      *browser
	cursor   string
	feeds    map[int64]api.SyncFeed
	twts     map[int64]map[string]api.SyncTwt // by feed, then hash
	account  api.SyncAccount
	complete map[int64]bool // feeds whose older twts it has
	pages    int
}

func newReplica(app *browser) *replica {
	return &replica{app: app, feeds: map[int64]api.SyncFeed{}, twts: map[int64]map[string]api.SyncTwt{}, complete: map[int64]bool{}}
}

func (a *replica) get(q url.Values) api.Sync {
	t := a.app.p.t
	t.Helper()
	var out api.Sync
	code, prob := a.app.do("GET", "/api/sync?"+q.Encode(), nil, &out)
	expect(t, "sync", code, prob, 200, "")
	for _, f := range out.Feeds {
		a.feeds[f.ID] = f
	}
	for _, tw := range out.Twts {
		if a.twts[tw.FeedID] == nil {
			a.twts[tw.FeedID] = map[string]api.SyncTwt{}
		}
		a.twts[tw.FeedID][tw.Hash] = tw
	}
	for _, g := range out.Gone {
		delete(a.twts[g.FeedID], g.Hash)
	}
	return out
}

// sync does what an app does: changes since the last time, then the feeds
// it's to have whole and hasn't.
func (a *replica) sync() *replica {
	a.app.p.t.Helper()
	first := a.cursor == ""
	for {
		out := a.get(url.Values{"since": {a.cursor}, "feeds": {a.account.FeedsTag}})
		a.pages++
		a.cursor = out.Cursor
		if out.More {
			continue
		}
		feeds := out.Account.Feeds
		if feeds == nil {
			feeds = a.account.Feeds
		}
		a.account = *out.Account
		a.account.Feeds = feeds
		break
	}
	for _, f := range a.account.Feeds {
		if first || a.complete[f.ID] {
			a.complete[f.ID] = true
			continue
		}
		for cursor := ""; ; {
			out := a.get(url.Values{"feed": {itoa(f.ID)}, "since": {cursor}})
			if cursor = out.Cursor; !out.More {
				break
			}
		}
		a.complete[f.ID] = true
	}
	return a
}

// texts are the twts it has of the feeds it's to have whole.
func (a *replica) texts() []string {
	var out []string
	for _, f := range a.account.Feeds {
		for _, tw := range a.twts[f.ID] {
			out = append(out, f.URL+" "+tw.Hash+" "+tw.Text)
		}
	}
	slices.Sort(out)
	return out
}

// same fails unless a holds what an app that starts over would.
func (a *replica) same(what string) {
	a.app.p.t.Helper()
	fresh := newReplica(a.app).sync()
	got, want := a.texts(), fresh.texts()
	if !slices.Equal(got, want) {
		a.app.p.t.Fatalf("%s: the app has\n  %s\nand the pod\n  %s", what, strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

func (a *replica) has(text string) bool {
	for _, ts := range a.twts {
		for _, tw := range ts {
			if strings.Contains(tw.Text, text) {
				return true
			}
		}
	}
	return false
}

func TestSyncFollowsEveryChange(t *testing.T) {
	p, fx, clk, people := syncPod(t)
	ada, bob, carol := people["ada"], people["bob"], people["carol"]
	ada.follow(fx.feed("lyse"), "lysander")
	p.sync()

	a := newReplica(ada.connect("tui")).sync()
	if a.pages != 1 || len(a.texts()) == 0 {
		t.Fatalf("first sync: %d pages, %d twts", a.pages, len(a.texts()))
	}
	var lyse api.SyncFeed
	for _, f := range a.account.Feeds {
		if f.Sub == "follow" {
			lyse = f
		}
	}
	if lyse.As != "lysander" || lyse.URL != fx.feed("lyse") || lyse.Local {
		t.Errorf("lyse = %+v", lyse)
	}
	// Nothing new: the same cursor, and the feeds left out.
	before := a.cursor
	out := a.get(url.Values{"since": {a.cursor}, "feeds": {a.account.FeedsTag}})
	if out.Cursor != before || len(out.Twts)+len(out.Gone) != 0 || out.Account.Feeds != nil || out.Account.FeedsTag != a.account.FeedsTag {
		t.Errorf("idle sync = %+v", out)
	}

	// The pod's people, whom ada doesn't follow.
	tw := bob.post(api.PostRequest{Text: "Bob's first."})
	a.sync().same("a post")
	if !a.has("Bob's first.") || !slices.Contains(a.account.Unread, tw.Hash) {
		t.Errorf("bob's post: unread %v", a.account.Unread)
	}
	clk.add(time.Second)
	var edited api.Twt
	code, prob := bob.do("PATCH", "/api/twts/"+tw.Hash, api.EditRequest{Text: "Bob's first, edited."}, &edited)
	expect(t, "edit", code, prob, 200, "")
	a.sync().same("an edit")
	if a.has("Bob's first.") || !a.has("Bob's first, edited.") {
		t.Error("the edit isn't there")
	}
	code, _ = bob.do("DELETE", "/api/twts/"+edited.Hash, nil, nil)
	if code >= 300 {
		t.Fatalf("delete: %d", code)
	}
	a.sync().same("a delete")
	if a.has("Bob's first") {
		t.Error("the deleted twt is still there")
	}

	// A fetched feed gains a twt, and another is followed, whose twts the
	// pod has had for longer than the app's cursor.
	carol.follow(fx.feed("movq"))
	clk.add(10 * time.Minute)
	fx.fx.AddTwt("lyse", clk.now(), "Fresh from lyse.")
	p.sync()
	a.sync().same("a fetch")
	if !a.has("Fresh from lyse.") {
		t.Error("the fetched twt isn't there")
	}
	n := len(a.texts())
	movq := ada.follow(fx.feed("movq"))
	a.sync().same("a follow")
	if len(a.texts()) <= n {
		t.Error("following brought nothing")
	}
	ada.do("DELETE", "/api/follows/"+itoa(movq.ID), nil, nil)
	a.sync().same("an unfollow")

	// A reply from a feed ada doesn't follow, to a twt of hers.
	mine := ada.post(api.PostRequest{Text: "Ada asks."})
	clk.add(10 * time.Minute)
	fx.fx.AddTwt("movq", clk.now(), "(#"+mine.Hash+") movq answers.")
	p.sync()
	if a.sync(); !a.has("movq answers.") {
		t.Error("the answer isn't there")
	}

	// Someone joins the pod, and someone leaves it.
	var inv api.Invite
	p.s.limits = newLimiter()
	ada.do("POST", "/api/me/invites", nil, &inv)
	dan := p.browser()
	dan.do("POST", "/api/join", api.JoinRequest{Code: inv.URL[strings.LastIndex(inv.URL, "/")+1:], Nick: "dan", Password: "dans password"}, nil)
	dan.post(api.PostRequest{Text: "Dan is here."})
	if a.sync().same("a newcomer"); !a.has("Dan is here.") {
		t.Error("dan's twt isn't there")
	}
	yes := true
	ada.do("PATCH", "/api/admin/users/"+itoa(p.userID("dan")), api.AdminUserChange{Disabled: &yes}, nil)
	code, prob = ada.do("DELETE", "/api/admin/users/"+itoa(p.userID("dan")), nil, nil)
	if code >= 300 {
		t.Fatalf("delete dan: %d %v", code, prob)
	}
	if a.sync().same("an account deleted"); a.has("Dan is here.") {
		t.Error("dan's twt is still there")
	}
}

// Two copies of a feed become one: the twts move to the one that stays.
func TestSyncFollowsAMerge(t *testing.T) {
	h := newCopyHost(t)
	p, _, _, people := syncPod(t)
	ada := people["ada"]
	ada.follow(h.url+"/", "dw")
	p.sync()
	a := newReplica(ada.connect("tui")).sync()
	ada.follow(h.own)
	p.sync()
	if n := len(ada.following()); n != 1 {
		t.Fatalf("ada follows %d feeds: they didn't merge", n)
	}
	a.sync().same("a merge")
	n := 0
	for _, ts := range a.twts {
		for _, tw := range ts {
			if tw.Text == "Another twt" {
				n++
			}
		}
	}
	if n != 1 {
		t.Errorf("a merged feed's twt is there %d times", n)
	}
}

// A held twt is known to its author's apps, and nobody else's: not its
// text, nor its hash when it goes.
func TestSyncKeepsHeldTwtsToTheirAuthor(t *testing.T) {
	_, _, clk, people := syncPod(t)
	ada, bob := people["ada"], people["bob"]
	code, prob := bob.do("PUT", "/api/me/settings", map[string]int{"holdSeconds": 60}, nil)
	expect(t, "hold", code, prob, 200, "")
	as, bs := newReplica(ada.connect("ada's")).sync(), newReplica(bob.connect("bob's")).sync()
	silent := func(what string, hashes ...string) {
		t.Helper()
		out := as.get(url.Values{"since": {as.cursor}})
		as.cursor = out.Cursor
		for _, h := range hashes {
			for _, tw := range out.Twts {
				if tw.Hash == h {
					t.Errorf("%s: ada gets %q", what, tw.Text)
				}
			}
			for _, g := range out.Gone {
				if g.Hash == h {
					t.Errorf("%s: ada hears %s is gone", what, h)
				}
			}
			var look api.Sync
			as.app.do("POST", "/api/twts/lookup", api.TwtsRequest{Hashes: []string{h}, Conversations: true}, &look)
			if len(look.Twts) != 0 {
				t.Errorf("%s: ada looks up %q", what, look.Twts[0].Text)
			}
		}
		var feed api.Sync
		as.app.do("GET", "/api/sync?feed="+itoa(bob.ownFeed().ID), nil, &feed)
		if len(feed.Twts) != 0 {
			t.Errorf("%s: bob's feed page has %q", what, feed.Twts[0].Text)
		}
	}

	tw := bob.post(api.PostRequest{Text: "Not yet."})
	bs.sync()
	held := bs.twts[bob.ownFeed().ID][tw.Hash]
	if !held.Held || bs.account.Hold.Pending != 1 || bs.account.Hold.Until == 0 {
		t.Fatalf("bob's held twt = %+v, hold %+v", held, bs.account.Hold)
	}
	silent("held", tw.Hash)

	clk.add(time.Second)
	var edited api.Twt
	code, prob = bob.do("PATCH", "/api/twts/"+tw.Hash, api.EditRequest{Text: "Not just yet."}, &edited)
	expect(t, "edit a held twt", code, prob, 200, "")
	silent("edited", tw.Hash, edited.Hash)
	bob.do("DELETE", "/api/twts/"+edited.Hash, nil, nil)
	silent("deleted", tw.Hash, edited.Hash)
	if bs.sync(); bs.has("yet.") || bs.account.Hold.Pending != 0 {
		t.Error("bob's app keeps the twt he deleted")
	}

	tw = bob.post(api.PostRequest{Text: "Out it goes."})
	silent("held again", tw.Hash)
	if code, prob := bs.app.do("POST", "/api/holds/release", nil, nil); code >= 300 {
		t.Fatalf("release: %d %v", code, prob)
	}
	if as.sync(); !as.has("Out it goes.") {
		t.Error("released, ada's app hasn't it")
	}
	if bs.sync(); bs.twts[bob.ownFeed().ID][tw.Hash].Held {
		t.Error("released, bob's app has it held")
	}
}

func TestSyncAccountAndMarks(t *testing.T) {
	p, fx, _, people := syncPod(t)
	ada := people["ada"]
	lyse := ada.follow(fx.feed("lyse"))
	p.sync()
	a := newReplica(ada.connect("tui")).sync()
	items, _ := ada.all("/api/timeline")
	if len(items) < 3 {
		t.Fatalf("%d twts", len(items))
	}
	hashes := []string{items[0].Hash, items[1].Hash}

	// Read and unread in batches, from the app; one at a time, on the web.
	var n map[string]int
	code, prob := a.app.do("POST", "/api/read", api.ReadRequest{Hashes: hashes, Unread: true}, &n)
	expect(t, "unread", code, prob, 200, "")
	if n["marked"] != 2 {
		t.Errorf("marked %v", n)
	}
	if a.sync(); len(a.account.Unread) != 2 {
		t.Errorf("unread = %v", a.account.Unread)
	}
	ada.do("PUT", "/api/twts/"+hashes[0]+"/read", nil, nil)
	if a.sync(); !slices.Equal(a.account.Unread, hashes[1:]) {
		t.Errorf("unread = %v, want %v", a.account.Unread, hashes[1:])
	}
	a.app.do("POST", "/api/read", api.ReadRequest{Hashes: hashes}, nil)
	if a.sync(); len(a.account.Unread) != 0 {
		t.Errorf("unread = %v", a.account.Unread)
	}
	code, prob = a.app.do("POST", "/api/read", api.ReadRequest{Hashes: make([]string, api.MaxLookup+1)}, nil)
	expect(t, "too many", code, prob, 422, "too_many")
	code, prob = a.app.do("POST", "/api/read", api.ReadRequest{}, nil)
	expect(t, "neither view nor hashes", code, prob, 422, "bad_view")

	ada.do("PUT", "/api/twts/"+hashes[0]+"/bookmark", nil, nil)
	ada.do("PUT", "/api/mutes/"+itoa(lyse.ID), nil, nil)
	ada.do("PUT", "/api/threads/"+hashes[1]+"/mute", nil, nil)
	ada.do("POST", "/api/me/filters", api.FilterRequest{Kind: "keyword", Value: "crypto"}, nil)
	a.sync()
	if acc := a.account; !slices.Equal(acc.Bookmarks, hashes[:1]) || !slices.Equal(acc.MutedFeeds, []string{lyse.URL}) ||
		len(acc.MutedThreads) != 1 || len(acc.Filters) != 1 || acc.Filters[0].Value != "crypto" {
		t.Errorf("account = %+v", acc)
	}
}

func TestSyncCursorsAndLookup(t *testing.T) {
	p, fx, _, people := syncPod(t)
	ada, bob := people["ada"], people["bob"]
	app := ada.connect("tui")
	a := newReplica(app).sync()

	// Another database's cursor, or one from before a backup was put back.
	for _, c := range []string{"nonsense", "abcdefgh.3", p.s.syncCursor(1 << 40)} {
		if out := a.get(url.Values{"since": {c}}); !out.Reset || out.Account != nil {
			t.Errorf("cursor %q: %+v", c, out)
		}
	}
	code, prob := app.do("GET", "/api/sync?feed=999", nil, nil)
	expect(t, "no such feed", code, prob, 404, "not_found")

	// A conversation between feeds ada doesn't follow, by any of its twts.
	bob.follow(fx.feed("movq"))
	bob.follow(fx.feed("prologic"))
	p.sync()
	var page api.Page[api.Conversation]
	bob.do("GET", "/api/conversations", nil, &page)
	checked := 0
	for _, c := range page.Items {
		if c.Replies == 0 {
			continue
		}
		var th api.Thread
		bob.do("GET", "/api/threads/"+c.RootHash, nil, &th)
		var want, got []string
		for _, n := range th.Nodes {
			if n.Twt != nil {
				want = append(want, n.Hash)
			}
		}
		// By its last twt, not its first.
		var out api.Sync
		code, prob := app.do("POST", "/api/twts/lookup", api.TwtsRequest{Hashes: []string{want[len(want)-1], "nosuchhash"}, Conversations: true}, &out)
		expect(t, "lookup", code, prob, 200, "")
		for _, tw := range out.Twts {
			got = append(got, tw.Hash)
		}
		slices.Sort(want)
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("conversation %s: %v, want %v", c.RootHash, got, want)
		}
		app.do("POST", "/api/twts/lookup", api.TwtsRequest{Hashes: want[:1]}, &out)
		if len(out.Twts) != 1 || out.Twts[0].Hash != want[0] || len(out.Feeds) != 1 {
			t.Errorf("one twt: %+v", out)
		}
		checked++
	}
	if checked == 0 {
		t.Error("no conversation with replies")
	}
}

// An app's stream is no visit, and ends soon after it's disconnected.
func TestAppEventStream(t *testing.T) {
	p, _, _, people := syncPod(t)
	p.s.keepalive = 50 * time.Millisecond
	ada := people["ada"]
	app := ada.connect("tui")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", p.srv.URL+"/api/events", nil)
	res, err := app.c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	sc := bufio.NewScanner(res.Body)
	next := func(event string) bool {
		for sc.Scan() {
			if sc.Text() == "event: "+event {
				return true
			}
		}
		return false
	}
	if !next(api.EventCounts) || !next(api.EventPing) {
		t.Fatalf("stream: %v", sc.Err())
	}
	p.s.visits.mu.Lock()
	open := p.s.visits.open[p.userID("ada")]
	p.s.visits.mu.Unlock()
	if open != 0 {
		t.Error("an app's stream counts as a visit")
	}
	ada.do("DELETE", "/api/apps/"+itoa(ada.apps()[0].ID), nil, nil)
	for sc.Scan() {
	}
	if ctx.Err() != nil {
		t.Error("disconnected, the stream goes on")
	}
}

// An app has the pod load a feed's archives, then gets their twts with the
// feed's next pages. A feed with no twts at all still says what it is.
func TestSyncOneFeedAndItsArchives(t *testing.T) {
	p, _, _, people := syncPod(t)
	ada := people["ada"]
	feedURL, _, twts := archiveHost(t)
	ref := ada.follow(feedURL)
	p.sync()
	app := ada.connect("tui")

	cursor := ""
	page := func() []string {
		t.Helper()
		var out api.Sync
		code, prob := app.do("GET", "/api/sync?feed="+itoa(ref.ID)+"&since="+cursor, nil, &out)
		expect(t, "feed page", code, prob, 200, "")
		if out.Account != nil || out.More || len(out.Feeds) != 1 || out.Feeds[0].ID != ref.ID || !out.Feeds[0].Archives {
			t.Errorf("page of one feed: %+v", out)
		}
		cursor = out.Cursor
		var texts []string
		for _, tw := range out.Twts {
			if tw.Archived != (twts[tw.Text] != "" && tw.Text != "Fresh, in the main feed" && !strings.Contains(tw.Text, "Answering")) {
				t.Errorf("%q archived %v", tw.Text, tw.Archived)
			}
			texts = append(texts, tw.Text)
		}
		return texts
	}
	if got := page(); len(got) != 2 {
		t.Fatalf("the feed: %q", got)
	}
	for i, want := range []string{"A year ago, in the second archive", "The oldest twt, in the first archive"} {
		var loaded api.ArchiveLoaded
		code, prob := app.do("POST", "/api/feeds/"+itoa(ref.ID)+"/archive", nil, &loaded)
		expect(t, "load", code, prob, 200, "")
		if loaded.Added != 1 || loaded.More != (i == 0) {
			t.Errorf("archive %d: %+v", i, loaded)
		}
		if got := page(); len(got) != 1 || got[0] != want {
			t.Errorf("archive %d: %q, want %q", i, got, want)
		}
	}
	var loaded api.ArchiveLoaded
	app.do("POST", "/api/feeds/"+itoa(ref.ID)+"/archive", nil, &loaded)
	if got := page(); loaded.More || loaded.Added != 0 || len(got) != 0 {
		t.Errorf("past the end: %+v, %q", loaded, got)
	}
	code, prob := app.do("POST", "/api/feeds/999/archive", nil, nil)
	expect(t, "no such feed", code, prob, 404, "not_found")

	ref = people["carol"].ownFeed()
	cursor = ""
	var out api.Sync
	app.do("GET", "/api/sync?feed="+itoa(ref.ID), nil, &out)
	if len(out.Twts) != 0 || len(out.Feeds) != 1 || out.Feeds[0].Nick != "carol" {
		t.Errorf("a feed with no twts: %+v", out)
	}
}
