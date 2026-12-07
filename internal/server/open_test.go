package server

import (
	"slices"
	"strings"
	"testing"
	"time"

	"git.mills.io/fastidious/twtxter-web/internal/api"
)

// With the switch on, anyone reads the pod signed out: what its people
// write and the conversations they take part in, their feeds, and any
// conversation the pod has by its link, whole. Nothing else, and nothing
// held, disabled or written.
func TestOpenReading(t *testing.T) {
	p, fx, _, people := syncPod(t)
	ada, bob, carol := people["ada"], people["bob"], people["carol"]
	anon := p.browser()

	hello := ada.post(api.PostRequest{Text: "Hello from ada"})
	lyse := bob.follow(fx.feed("lyse"))
	p.sync()
	var tl api.Page[api.Twt]
	bob.do("GET", "/api/timeline", nil, &tl)
	var joined, apart *api.Twt
	for i := range tl.Items {
		r := &tl.Items[i]
		switch {
		case r.Feed.Local:
		case joined == nil:
			joined = r
		case apart == nil && r.Root != joined.Root:
			apart = r
		}
	}
	if joined == nil || apart == nil {
		t.Fatalf("want two remote conversations in bob's timeline, got %d twts", len(tl.Items))
	}
	reply := bob.post(api.PostRequest{Text: "Nice one", ReplyTo: joined.Hash})

	// Off, as it starts: signed out reads nothing but the public pages.
	if s := anon.session(); s.Pod.OpenReading {
		t.Fatal("open reading is on before anyone turned it on")
	}
	code, prob := anon.do("GET", "/api/pod", nil, nil)
	expect(t, "the pod, closed", code, prob, 401, "signed_out")
	// Nor does a link to an outside twt unfurl with its words.
	if _, _, body := p.get("/t/" + joined.Hash); meta(body)["og:title"] != "twtxter" {
		t.Errorf("an outside twt's page, closed: %v", meta(body))
	}

	// Only an admin turns it on.
	code, prob = bob.do("PUT", "/api/admin/reading", api.OpenReadingRequest{Open: true}, nil)
	expect(t, "bob turning it on", code, prob, 403, "not_admin")
	var pod api.Pod
	code, prob = ada.do("PUT", "/api/admin/reading", api.OpenReadingRequest{Open: true}, &pod)
	expect(t, "ada turning it on", code, prob, 200, "")
	if !pod.OpenReading || !anon.session().Pod.OpenReading {
		t.Fatalf("on, the pod says %+v", pod)
	}
	// Now it does; its author has no page here.
	if m := meta(func() string { _, _, b := p.get("/t/" + joined.Hash); return b }()); !strings.HasPrefix(m["og:title"], joined.Feed.Nick+": “") ||
		m["og:url"] != "http://pod.test/t/"+joined.Hash || m["article:author"] != "" {
		t.Errorf("an outside twt's page, open: %v", m)
	}

	// The pod's list: its people's twts and those of whoever they talk
	// with, nothing anyone's own or unread.
	var page api.Page[api.Twt]
	code, prob = anon.do("GET", "/api/pod", nil, &page)
	expect(t, "the pod, open", code, prob, 200, "")
	hashes := map[string]bool{}
	for _, tw := range page.Items {
		hashes[tw.Hash] = true
		if !tw.Feed.Local && tw.Root != joined.Root || tw.State.Own || !tw.State.Read || tw.State.Bookmarked {
			t.Errorf("signed out, the pod lists %s by %s with %+v", tw.Hash, tw.Feed.Nick, tw.State)
		}
	}
	if !hashes[hello.Hash] || !hashes[reply.Hash] || !hashes[joined.Hash] {
		t.Errorf("the open pod lists %v, want ada's twt, bob's reply and the twt he answered", hashes)
	}
	if hashes[apart.Hash] {
		t.Error("the open pod lists a twt from a conversation nobody here is in")
	}
	var convs api.Page[api.Conversation]
	code, prob = anon.do("GET", "/api/pod?view=grouped", nil, &convs)
	expect(t, "the pod's conversations", code, prob, 200, "")
	found := false
	for _, c := range convs.Items {
		if c.Unread != 0 {
			t.Errorf("signed out, %s has %d unread", c.RootHash, c.Unread)
		}
		if c.RootHash == joined.Root {
			found = true
			if c.Root == nil || c.Root.Feed.Local || c.Replies < 1 {
				t.Errorf("bob's conversation, grouped: %+v", c)
			}
		}
	}
	if !found {
		t.Errorf("the pod's conversations leave out the one bob joined")
	}

	// A conversation someone here takes part in is whole.
	var th api.Thread
	code, prob = anon.do("GET", "/api/threads/"+reply.Hash, nil, &th)
	expect(t, "bob's conversation", code, prob, 200, "")
	whole := map[string]bool{}
	for _, n := range th.Nodes {
		if n.Twt != nil {
			whole[n.Twt.Hash] = true
		}
	}
	if !whole[joined.Hash] || !whole[reply.Hash] {
		t.Errorf("bob's conversation, signed out, holds %v", whole)
	}
	var one api.Twt
	code, prob = anon.do("GET", "/api/twts/"+joined.Hash, nil, &one)
	expect(t, "the remote twt bob answered", code, prob, 200, "")
	// One nobody here is in opens by its link too, though the pod's list
	// leaves it out (above); a hash the pod hasn't seen doesn't.
	th = api.Thread{}
	code, prob = anon.do("GET", "/api/threads/"+apart.Hash, nil, &th)
	expect(t, "a conversation nobody here is in", code, prob, 200, "")
	if !slices.ContainsFunc(th.Nodes, func(n api.ThreadNode) bool { return n.Twt != nil && n.Twt.Hash == apart.Hash }) {
		t.Errorf("a conversation nobody here is in, signed out, holds %+v", th.Nodes)
	}
	code, prob = anon.do("GET", "/api/twts/"+apart.Hash, nil, nil)
	expect(t, "a twt nobody here answered", code, prob, 200, "")
	for _, path := range []string{"/api/threads/zzzzzzz", "/api/twts/zzzzzzz"} {
		code, prob = anon.do("GET", path, nil, nil)
		expect(t, "a hash the pod hasn't seen, at "+path, code, prob, 404, "not_found")
	}

	// The feeds of the people here; not the ones fetched.
	adaFeed := itoa(ada.session().User.Feed.ID)
	for _, path := range []string{"/api/feeds/" + adaFeed, "/api/feeds/" + adaFeed + "/twts", "/api/feeds/" + adaFeed + "/card"} {
		code, prob = anon.do("GET", path, nil, nil)
		expect(t, "ada's feed at "+path, code, prob, 200, "")
	}
	for _, path := range []string{"/api/feeds/" + itoa(lyse.ID), "/api/feeds/" + itoa(lyse.ID) + "/twts", "/api/feeds/" + itoa(lyse.ID) + "/card"} {
		code, prob = anon.do("GET", path, nil, nil)
		expect(t, "a fetched feed at "+path, code, prob, 404, "not_found")
	}

	// Everything else still needs signing in, writes above all.
	for _, path := range []string{"/api/timeline", "/api/timeline?view=grouped", "/api/conversations", "/api/mentions", "/api/bookmarks",
		"/api/search?q=hello", "/api/counts", "/api/events", "/api/following", "/api/discover", "/api/nicks?q=a",
		"/api/twts/" + hello.Hash + "/reply", "/api/mutes"} {
		code, prob = anon.do("GET", path, nil, nil)
		expect(t, "signed out at "+path, code, prob, 401, "signed_out")
	}
	code, prob = anon.do("POST", "/api/twts", api.PostRequest{Text: "Let me in"}, nil)
	expect(t, "posting signed out", code, prob, 401, "signed_out")
	code, prob = anon.do("PUT", "/api/twts/"+hello.Hash+"/read", nil, nil)
	expect(t, "marking read signed out", code, prob, 401, "signed_out")

	// A held twt stays its author's, on the list, alone and on the card.
	set := *ada.session().Settings
	set.HoldSeconds = 600
	if code, prob := ada.do("PUT", "/api/me/settings", set, nil); code != 200 {
		t.Fatalf("hold: %d %v", code, prob)
	}
	held := ada.post(api.PostRequest{Text: "Not yet"})
	page = api.Page[api.Twt]{}
	anon.do("GET", "/api/pod", nil, &page)
	for _, tw := range page.Items {
		if tw.Hash == held.Hash {
			t.Error("the open pod lists ada's held twt")
		}
	}
	code, prob = anon.do("GET", "/api/twts/"+held.Hash, nil, nil)
	expect(t, "a held twt alone", code, prob, 404, "not_found")
	var card api.Card
	anon.do("GET", "/api/feeds/"+adaFeed+"/card", nil, &card)
	if card.Latest == nil || card.Latest.Hash != hello.Hash {
		t.Errorf("ada's card, signed out, shows %+v as her latest", card.Latest)
	}
	bob.do("GET", "/api/feeds/"+adaFeed+"/card", nil, &card)
	if card.Latest != nil && card.Latest.Hash == held.Hash {
		t.Error("ada's card shows bob her held twt")
	}

	// A disabled account's twts and feed are nobody's to read.
	solo := carol.post(api.PostRequest{Text: "Carol, alone"})
	aside := carol.post(api.PostRequest{Text: "Carol, aside", ReplyTo: apart.Hash})
	page = api.Page[api.Twt]{}
	anon.do("GET", "/api/pod", nil, &page)
	if !slices.ContainsFunc(page.Items, func(tw api.Twt) bool { return tw.Hash == apart.Hash }) {
		t.Error("the open pod leaves out the twt carol answered")
	}
	carolFeed := itoa(carol.session().User.Feed.ID)
	yes := true
	if code, prob := ada.do("PATCH", "/api/admin/users/"+itoa(p.userID("carol")), api.AdminUserChange{Disabled: &yes}, nil); code != 200 {
		t.Fatalf("disable carol: %d %v", code, prob)
	}
	page = api.Page[api.Twt]{}
	anon.do("GET", "/api/pod", nil, &page)
	for _, tw := range page.Items {
		if tw.Feed.Nick == "carol" {
			t.Error("the open pod lists a disabled account's twt")
		}
		if tw.Hash == apart.Hash {
			t.Error("the open pod lists a twt only a disabled account answered")
		}
	}
	for _, path := range []string{"/api/threads/" + solo.Hash, "/api/threads/" + aside.Hash, "/api/twts/" + aside.Hash} {
		code, prob = anon.do("GET", path, nil, nil)
		expect(t, "a disabled account's twt at "+path, code, prob, 404, "not_found")
	}
	th = api.Thread{}
	anon.do("GET", "/api/threads/"+apart.Hash, nil, &th)
	if slices.ContainsFunc(th.Nodes, func(n api.ThreadNode) bool { return n.Twt != nil && n.Twt.Hash == aside.Hash }) {
		t.Error("a conversation, signed out, shows a disabled account's reply")
	}
	code, prob = anon.do("GET", "/api/feeds/"+carolFeed, nil, nil)
	expect(t, "a disabled account's feed", code, prob, 404, "not_found")

	// The app's pages aren't for search engines; the public ones are.
	if _, h, _ := p.get("/"); h.Get("X-Robots-Tag") != "noindex" {
		t.Errorf("/ has X-Robots-Tag %q", h.Get("X-Robots-Tag"))
	}
	if _, h, _ := p.get("/t/" + reply.Hash); h.Get("X-Robots-Tag") != "noindex" {
		t.Errorf("a conversation has X-Robots-Tag %q", h.Get("X-Robots-Tag"))
	}
	if _, h, _ := p.get("/~ada/" + hello.Hash); h.Get("X-Robots-Tag") != "" {
		t.Errorf("a public twt page has X-Robots-Tag %q", h.Get("X-Robots-Tag"))
	}

	// Readers have their own rate limit.
	p.s.readLimits = newLimiterEvery(time.Hour, 2)
	for i := range 3 {
		code, prob = anon.do("GET", "/api/pod", nil, nil)
		if i < 2 && code != 200 || i == 2 && (code != 429 || prob.Code != "rate_limited") {
			t.Errorf("read %d: %d %v", i+1, code, prob)
		}
	}
	if code, _ := ada.do("GET", "/api/pod", nil, nil); code != 200 {
		t.Errorf("signed in, past the readers' limit: %d", code)
	}
	p.s.readLimits = newReadLimiter()

	// Off again, and it stays off for the next start.
	code, prob = ada.do("PUT", "/api/admin/reading", api.OpenReadingRequest{Open: false}, &pod)
	expect(t, "ada turning it off", code, prob, 200, "")
	code, prob = anon.do("GET", "/api/threads/"+reply.Hash, nil, nil)
	expect(t, "a conversation, closed again", code, prob, 401, "signed_out")
	if err := p.s.loadOpenReading(t.Context()); err != nil || p.s.openReading.Load() {
		t.Errorf("reloaded, open reading is %v (%v)", p.s.openReading.Load(), err)
	}
}
