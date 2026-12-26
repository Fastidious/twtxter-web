package server

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"git.mills.io/fastidious/twtxter-web/internal/api"
	"git.mills.io/fastidious/twtxter-web/internal/config"
	"git.mills.io/fastidious/twtxter-web/internal/events"
	"git.mills.io/fastidious/twtxter-web/internal/store"
)

// readerHost has the feeds of people who read feeds on the pod, and a
// whoFollows list as yarnd serves it: JSON only to this exact Accept
// header, and each link once.
type readerHost struct {
	url    string
	mu     sync.Mutex
	files  map[string]string
	hits   map[string]int
	whole  map[string]int // of them, those answered with the file
	agents map[string]string
	tokens map[string]string // token: the list
	moves  map[string]string // path: where it redirects for good
	dated  map[string]string // path: its Last-Modified, whatever it says
}

func newReaderHost(t *testing.T) *readerHost {
	h := &readerHost{files: map[string]string{}, hits: map[string]int{}, whole: map[string]int{}, agents: map[string]string{}, tokens: map[string]string{}, moves: map[string]string{}, dated: map[string]string{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.hits[r.URL.Path]++
		h.agents[r.URL.Path] = r.UserAgent()
		if r.URL.Path == "/whoFollows" {
			list, ok := h.tokens[r.URL.Query().Get("token")]
			delete(h.tokens, r.URL.Query().Get("token"))
			switch {
			case !ok:
				http.Error(w, "Token Not Found", http.StatusNotFound)
			case r.Header.Get("Accept") != "application/json":
				fmt.Fprint(w, "<html>Followers</html>")
			default:
				fmt.Fprint(w, list)
			}
			return
		}
		if to, ok := h.moves[r.URL.Path]; ok {
			http.Redirect(w, r, to, http.StatusMovedPermanently)
			return
		}
		body, ok := h.files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		if at, ok := h.dated[r.URL.Path]; ok {
			w.Header().Set("Last-Modified", at)
			if r.Header.Get("If-Modified-Since") == at {
				w.WriteHeader(http.StatusNotModified)
				return
			}
			h.whole[r.URL.Path]++
			fmt.Fprint(w, body)
			return
		}
		etag := fmt.Sprintf("\"%x\"", sha256.Sum256([]byte(body)))
		w.Header().Set("ETag", etag)
		if r.Header.Get("If-None-Match") == etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		h.whole[r.URL.Path]++
		fmt.Fprint(w, body)
	}))
	t.Cleanup(srv.Close)
	h.url = srv.URL
	return h
}

// feed puts a feed at /nick.txt, which follows these, and returns its URL.
func (h *readerHost) feed(nick string, follows ...string) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	body := "# nick = " + nick + "\n"
	for _, u := range follows {
		body += "# follow = someone " + u + "\n"
	}
	h.files["/"+nick+".txt"] = body + "2026-12-01T10:00:00Z\thello from " + nick + "\n"
	return h.url + "/" + nick + ".txt"
}

func (h *readerHost) page(path, body string) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.files[path] = body
	return h.url + path
}

func (h *readerHost) move(path, to string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.moves[path] = to
}

func (h *readerHost) who(token, list string) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.tokens[token] = list
	return fmt.Sprintf("yarnd/0.16.0@b24c0303 2026-11-21T07:07:45+10:00 go1.27.4 (~%s/whoFollows?followers=2&token=%s; contact=%s/support)", h.url, token, h.url)
}

func (h *readerHost) count(path string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.hits[path]
}

// read is how often a file was asked for, and how often it was sent.
func (h *readerHost) read(path string) (asked, sent int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.hits[path], h.whole[path]
}

func one(u, nick string) string { return fmt.Sprintf("jenny/1.0 (+%s; @%s)", u, nick) }

// read fetches a path as a client with this User-Agent, then lets the pod
// look at whoever it named.
func (p *testPod) read(path, ua string) {
	p.t.Helper()
	if code, _, _ := p.get(path, "User-Agent", ua); code != 200 {
		p.t.Fatalf("GET %s: %d", path, code)
	}
	p.looks()
}

// looks does the queued looks at followers.
func (p *testPod) looks() {
	for {
		select {
		case j := <-p.s.followers.queue:
			p.s.doFollow(context.Background(), j)
		default:
			return
		}
	}
}

// followers says who follows b: "zed", "zed?" when unconfirmed, with "!"
// for the new ones, and how many more do privately.
func (b *browser) followers() string {
	b.p.t.Helper()
	var fs api.Followers
	if code, prob := b.do("GET", "/api/followers", nil, &fs); code != 200 {
		b.p.t.Fatalf("followers: %d %v", code, prob)
	}
	var out []string
	for _, f := range fs.Items {
		n := f.Feed.Nick
		if !f.Confirmed {
			n += "?"
		}
		if f.New {
			n += "!"
		}
		out = append(out, n)
	}
	if fs.Private > 0 {
		out = append(out, fmt.Sprintf("+%d", fs.Private))
	}
	return strings.Join(out, " ")
}

func (b *browser) wantFollowers(what, want string) {
	b.p.t.Helper()
	if got := b.followers(); got != want {
		b.p.t.Errorf("%s: %q, want %q", what, got, want)
	}
}

const adaFeed = "http://pod.test/~ada/twtxt.txt"

// Whoever fetches a feed here says who follows it. The pod looks at each
// follower's feed before it lists them: one that names the feed back
// confirms it, and is a feed of the pod's from then on.
func TestFollowersFromRequests(t *testing.T) {
	p, _, clk, people := syncPod(t)
	ada, bob := people["ada"], people["bob"]
	h := newReaderHost(t)
	feedCount := func() int {
		var f api.Feed
		ada.do("GET", fmt.Sprintf("/api/feeds/%d", ada.session().User.Feed.ID), nil, &f)
		return f.Followers
	}

	ch, stop := p.s.hub.Subscribe(p.userID("ada"))
	defer stop()
	amy := h.feed("amy", adaFeed)
	p.read("/~ada/twtxt.txt", one(amy, "amy"))
	ada.wantFollowers("one who lists her", "amy!")
	if _, ok := waitFor(ch, time.Second, func(e events.Event) bool { return e.Name == api.EventFollowers }); !ok {
		t.Error("no followers event")
	}
	if n := feedCount(); n != 1 {
		t.Errorf("ada's follower count %d, want 1", n)
	}
	if ua := h.agents["/amy.txt"]; ua != "twtxterd/test" {
		t.Errorf("looked at amy's feed as %q: that isn't following it", ua)
	}

	// One who doesn't is listed, not counted, and leaves no feed behind.
	clk.add(time.Minute)
	zed := h.feed("zed")
	p.read("/~ada/twtxt.txt", one(zed, "zedd"))
	ada.wantFollowers("one who doesn't", "zed?! amy!")
	if n := feedCount(); n != 1 {
		t.Errorf("an unconfirmed follower counts: %d", n)
	}
	if _, err := p.st.FeedByNorm(context.Background(), zed); err != store.ErrNotFound {
		t.Errorf("the pod keeps an unconfirmed follower's feed: %v", err)
	}
	bob.wantFollowers("bob's", "")

	// Seen, and the same follower again: no news. Their feed is only asked
	// whether it changed.
	if code, _ := ada.do("POST", "/api/followers/seen", nil, nil); code != 204 {
		t.Errorf("seen: %d", code)
	}
	clk.add(2 * time.Hour)
	p.read("/~ada/twtxt.txt", one(zed, "zed"))
	ada.wantFollowers("once seen", "zed? amy")
	if asked, sent := h.read("/zed.txt"); asked != 2 || sent != 1 {
		t.Errorf("asked for zed's feed %d times and got it %d, want 2 and 1", asked, sent)
	}

	// A list, as a pod with several followers links to. Someone on this
	// pod is none of its business: their feed here says.
	p.read("/~ada/twtxt.txt", h.who("t1", fmt.Sprintf(`{"cat":%q,"dan":%q,"bob":"http://pod.test/~bob/twtxt.txt"}`, h.feed("cat", adaFeed), h.feed("dan"))))
	for _, n := range []string{"cat!", "dan?!"} {
		if got := ada.followers(); !strings.Contains(got, n) || strings.Contains(got, "bob") {
			t.Errorf("a whoFollows list: %q, want %s and no bob", got, n)
		}
	}
	// Within the hour the list isn't asked for again.
	p.read("/~ada/twtxt.txt", h.who("t2", `{}`))
	if n := h.count("/whoFollows"); n != 1 {
		t.Errorf("asked for the list %d times within the hour", n)
	}

	// Not followers: archives and avatars, other clients, made-up feeds.
	n := ada.followers()
	eve := h.feed("eve")
	p.get("/~ada/avatar.png", "User-Agent", one(eve, "eve"))
	p.get("/~ada/twtxt-archive-1.txt", "User-Agent", one(eve, "eve"))
	p.looks()
	for _, ua := range []string{
		"curl/8.0", "yarnd/0.16 (Pod: x Support: https://x.example/support)",
		one(h.url+"/nothing.txt", "nobody"),
		one(h.page("/page", "<!doctype html><html><body>Hello</body></html>"), "page"),
		one("javascript:alert(1)", "js"),
		one("http://10.0.0.1/twtxt.txt", "inside"),
		"x/1 (~http://10.0.0.1/whoFollows?token=x; contact=y)",
		one("https://x.example/"+strings.Repeat("a", 3000), "long"),
	} {
		p.read("/~ada/twtxt.txt", ua)
	}
	if got := ada.followers(); got != n {
		t.Errorf("made-up followers: %q, want %q", got, n)
	}
	before := h.count("/nothing.txt")
	clk.add(2 * time.Hour)
	p.read("/~ada/twtxt.txt", one(h.url+"/nothing.txt", "nobody"))
	if got := h.count("/nothing.txt"); got != before {
		t.Error("looked again within a day at an address with no feed")
	}
}

// A pod's and a person's own domains count too.
func TestFollowersOnDomains(t *testing.T) {
	p, _, _, people := syncPod(t)
	ada := people["ada"]
	txt := map[string][]string{}
	p.s.lookupTXT = func(_ context.Context, name string) ([]string, error) { return txt[name], nil }
	h := newReaderHost(t)
	onHost := func(host, path, ua string) {
		t.Helper()
		req, _ := http.NewRequest("GET", p.srv.URL+path, nil)
		req.Host = host
		req.Header.Set("User-Agent", ua)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 200 {
			t.Fatalf("%s%s: %d", host, path, res.StatusCode)
		}
		p.looks()
	}
	if code, prob := ada.do("POST", "/api/admin/domains", api.DomainRequest{Host: "pods.example.com"}, nil); code != 201 {
		t.Fatal(code, prob)
	}
	if code, prob := ada.do("POST", "/api/me/domains/pods.example.com/use", nil, nil); code != 200 {
		t.Fatal(code, prob)
	}
	onHost("pods.example.com", "/~ada/twtxt.txt", one(h.feed("amy"), "amy"))
	ada.wantFollowers("on a pod domain", "amy?!")

	// A feed named her domain's address before it was hers: with the
	// domain she has its followers, which are no news.
	zed := h.feed("zed", "http://ada.example.com/twtxt.txt")
	people["bob"].follow(zed)
	p.sync()
	ada.wantFollowers("before the domain", "amy?!")
	p.verifiedDomain(ada, txt, "ada.example.com")
	p.s.sweepFollowers(context.Background())
	ada.wantFollowers("with the domain", "amy?! zed")
	onHost("ada.example.com", "/twtxt.txt", one(h.feed("cat", "http://ada.example.com/twtxt.txt"), "cat"))
	ada.wantFollowers("in the week after it", "amy?! cat zed")
}

// People here follow each other in their feed files. Those who keep their
// follows to themselves are a number, and named nowhere.
func TestFollowersOnThePod(t *testing.T) {
	p, _, clk, people := syncPod(t)
	ada, bob, carol := people["ada"], people["bob"], people["carol"]
	ctx := context.Background()
	if err := p.s.sync.SetFollowsPublic(ctx, p.userID("carol"), false); err != nil {
		t.Fatal(err)
	}
	ref := bob.follow(adaFeed)
	carol.follow(adaFeed)
	ada.wantFollowers("bob, and carol privately", "bob! +1")

	followsYou := func(nick string) bool {
		t.Helper()
		var f api.Feed
		if code, _ := ada.do("GET", fmt.Sprintf("/api/feeds/%d", people[nick].session().User.Feed.ID), nil, &f); code != 200 {
			t.Fatal(nick, code)
		}
		return f.FollowsYou
	}
	if !followsYou("bob") || followsYou("carol") {
		t.Errorf("follows you: bob %v, carol %v; want bob alone", followsYou("bob"), followsYou("carol"))
	}

	// Bob hides his: he's a number too. Then he shows them again.
	if err := p.s.sync.SetFollowsPublic(ctx, p.userID("bob"), false); err != nil {
		t.Fatal(err)
	}
	ada.wantFollowers("both privately", "+2")
	if err := p.s.sync.SetFollowsPublic(ctx, p.userID("bob"), true); err != nil {
		t.Fatal(err)
	}
	ada.wantFollowers("bob shows his", "bob! +1")
	if code, _ := bob.do("DELETE", fmt.Sprintf("/api/follows/%d", ref.ID), nil, nil); code != 204 {
		t.Fatal(code)
	}
	ada.wantFollowers("bob unfollowed", "+1")

	// Only for the person followed.
	if code, _ := p.browser().do("GET", "/api/followers", nil, nil); code != 401 {
		t.Errorf("signed out: %d", code)
	}

	// An import brings readers the pod hadn't seen: old news for a week.
	h := newReaderHost(t)
	old := h.feed("olddan")
	var inv api.Invite
	ada.do("POST", "/api/me/invites", nil, &inv)
	dan := p.browser()
	dan.do("POST", "/api/join", api.JoinRequest{Code: inv.URL[strings.LastIndex(inv.URL, "/")+1:], Nick: "dan", Password: "dans password"}, nil)
	amy := h.feed("amy", old)
	bob.follow(amy)
	p.sync()
	if code, prob := dan.do("POST", "/api/me/import", api.ImportRequest{URL: old}, nil); code != 202 {
		t.Fatal(code, prob)
	}
	p.s.imports.Wait()
	dan.wantFollowers("after the import", "amy")
	p.read("/~dan/twtxt.txt", one(h.feed("zed"), "zed"))
	dan.wantFollowers("found in the week after", "amy zed?")
	clk.add(8 * 24 * time.Hour)
	p.read("/~dan/twtxt.txt", one(h.feed("cat"), "cat"))
	dan.wantFollowers("found later", "cat?! amy zed?")
}

// The pod looks again, once a day, at the followers' feeds: that's how it learns they stopped, or started saying so.
func TestFollowersRecheck(t *testing.T) {
	p, _, clk, people := syncPod(t)
	ada := people["ada"]
	ctx := context.Background()
	h := newReaderHost(t)
	week := func() {
		clk.add(7*24*time.Hour + time.Hour)
		p.s.sweepFollowers(ctx)
		p.s.recheckFollowers(ctx)
		p.looks()
	}
	p.read("/~ada/twtxt.txt", one(h.feed("amy", adaFeed), "amy"))
	p.read("/~ada/twtxt.txt", one(h.feed("zed"), "zed"))
	ada.do("POST", "/api/followers/seen", nil, nil)
	ada.wantFollowers("at first", "amy zed?")

	h.feed("amy")
	h.feed("zed", adaFeed)
	week()
	ada.wantFollowers("amy unfollowed, zed says so", "zed")

	// Zed's feed is gone: for a month it may come back.
	h.mu.Lock()
	delete(h.files, "/zed.txt")
	h.mu.Unlock()
	week()
	ada.wantFollowers("zed's feed gone", "zed")
	for range 5 {
		week()
	}
	ada.wantFollowers("for over a month", "")
}

// A page where a confirmed follower's feed was names no one any more.
func TestFollowersFeedTurnedPage(t *testing.T) {
	p, _, clk, people := syncPod(t)
	h := newReaderHost(t)
	p.read("/~ada/twtxt.txt", one(h.feed("amy", adaFeed), "amy"))
	people["ada"].wantFollowers("at first", "amy!")
	h.page("/amy.txt", "<!doctype html><html><body>Parked</body></html>")
	clk.add(recheckEvery + time.Hour)
	p.s.recheckFollowers(context.Background())
	p.looks()
	people["ada"].wantFollowers("with a page in its place", "")
}

// Clients name themselves in many ways before they say who follows: these
// have all fetched a feed here.
func TestReaderOf(t *testing.T) {
	const feed, list = "https://pod.example/~amy/twtxt.txt", "https://pod.example/whoFollows?followers=2&token=abc"
	for ua, want := range map[string]reader{
		"jenny/latest (+" + feed + "; @amy)":                                                                            {url: feed, nick: "amy"},
		"tt/2.0.0-alpha1 (+" + feed + "; @amy)":                                                                         {url: feed, nick: "amy"},
		"twtxterd/0.2.8 (+" + feed + "; @amy)":                                                                          {url: feed, nick: "amy"},
		"twtxterd/0.2.8 (518e973) (+" + feed + "; @amy)":                                                                {url: feed, nick: "amy"},
		"twtxterd/0.2.8 (518e973) (~" + list + "; contact=https://pod.example)":                                         {list: list},
		"twtxterd/0.2.8 (518e973) (~" + list + ")":                                                                      {list: list},
		"yarnd/0.16.0@b24c0303 2026-11-21T07:07:45+10:00 go1.27.4 (+" + feed + "; @amy)":                                {url: feed, nick: "amy"},
		"yarnd/0.16.0@b24c0303 2026-11-21T07:07:45+10:00 go1.27.4 (~" + list + "; contact=https://pod.example/support)": {list: list},
		"twtxterd/0.2.8 (518e973)":                                                                                      {},
		"twtxt-search/0.1.0 (+https://search.example)":                                                                  {},
		"gemsearch/1.0 (+https://search.example/about; pubnix discovery)":                                               {},
		"Mozilla/5.0 (compatible; bot/1.1 (+https://bots.example/crawler))":                                             {},
		"(+" + feed + "; @amy)":                                                                                         {},
		"":                                                                                                              {},
	} {
		if got := readerOf(ua); got != want {
			t.Errorf("%q: %+v, want %+v", ua, got, want)
		}
	}
}

// Someone on another twtxterd, whose version names its commit.
func TestFollowersFromTwtxterd(t *testing.T) {
	p, _, _, people := syncPod(t)
	h := newReaderHost(t)
	p.read("/~ada/twtxt.txt", "twtxterd/0.2.8 (518e973) (+"+h.feed("amy", adaFeed)+"; @amy)")
	people["ada"].wantFollowers("one on another pod", "amy!")
}

// followLine is the one "# follow" line of someone's feed file.
func (p *testPod) followLine(nick string) string {
	p.t.Helper()
	_, _, body := p.get("/~" + nick + "/twtxt.txt")
	var out []string
	for _, l := range strings.Split(body, "\n") {
		if strings.HasPrefix(l, "# follow ") {
			out = append(out, l[strings.LastIndex(l, " ")+1:])
		}
	}
	return strings.Join(out, " ")
}

// amyFeed is a feed that gives this address as its own, and answers ada
// in a twt of two days ago.
func amyFeed(p *testPod, own string, more ...string) string {
	at := func(d time.Duration) string { return p.s.now().Add(-d).UTC().Format(time.RFC3339) }
	body := "# nick = amy\n# url = " + own + "\n# follow = ada " + adaFeed + "\n" +
		at(48*time.Hour) + "\t@<ada " + adaFeed + "> Hello ada\n"
	return body + strings.Join(more, "")
}

// A follower's client may name their feed by another address than the one
// followed here. It's the same feed: what it says is no news, and it's
// still followed at an address that works.
func TestFollowersAtAnotherAddress(t *testing.T) {
	for _, redirects := range []bool{true, false} {
		t.Run(fmt.Sprintf("redirects=%v", redirects), func(t *testing.T) {
			p, _, clk, people := syncPod(t)
			ada, ctx := people["ada"], context.Background()
			h := newReaderHost(t)
			old := h.url + "/old/amy.txt"
			body := amyFeed(p, old)
			amy := h.page("/amy.txt", body)
			want := amy
			if redirects {
				h.move("/old/amy.txt", amy)
			} else {
				h.page("/old/amy.txt", body)
				want = old // served at both, it's followed where it says it is
			}
			ada.follow(amy)
			p.sync()
			tl, _ := ada.all("/api/timeline")
			if len(tl) != 1 {
				t.Fatalf("%d twts in ada's timeline, want 1", len(tl))
			}
			hash := tl[0].Hash
			if code, prob := ada.do("PUT", "/api/twts/"+hash+"/read", nil, nil); code != 204 {
				t.Fatalf("read: %d %v", code, prob)
			}
			before, err := p.s.st.TwtByHash(ctx, hash)
			if err != nil {
				t.Fatal(err)
			}

			clk.add(time.Minute)
			p.read("/~ada/twtxt.txt", one(old, "amy"))
			ada.wantFollowers("named at the other address", "amy!")
			fl := ada.following()
			if len(fl) != 1 || fl[0].Feed.URL != want || fl[0].Attention != "" {
				t.Errorf("ada follows %+v, want only %s, with nothing amiss", fl, want)
			}
			if got := p.followLine("ada"); got != want {
				t.Errorf("ada's feed follows %q, want %s", got, want)
			}
			tl, _ = ada.all("/api/timeline")
			if len(tl) != 1 || !tl[0].State.Read {
				t.Errorf("ada's timeline: %+v, want the one twt, still read", tl)
			}
			if after, err := p.s.st.TwtByHash(ctx, hash); err != nil || after.FirstSeen != before.FirstSeen {
				t.Errorf("first seen %d, %v; want %d as before", after.FirstSeen, err, before.FirstSeen)
			}

			// The pod doesn't look there again at every request.
			n := h.count("/old/amy.txt")
			clk.add(6 * time.Minute)
			p.read("/~ada/twtxt.txt", one(old, "amy"))
			if got := h.count("/old/amy.txt"); got != n {
				t.Errorf("looked at the other address %d times, want %d", got, n)
			}
		})
	}
}

// Nothing says that someone unfollowed, but their client no longer asks
// for the feed: the pod looks at theirs a few hours later, once, and not
// when only requests named them, since it has nothing to find there. While
// they ask, it reads theirs once an hour, for what they write.
func TestFollowersGoneSilent(t *testing.T) {
	p, _, clk, people := syncPod(t)
	ada, ctx := people["ada"], context.Background()
	h := newReaderHost(t)
	readers := []string{one(h.feed("amy", adaFeed), "amy"), one(h.feed("bea", adaFeed), "bea"), one(h.feed("zed"), "zed")}
	hours := func(n int, readers ...string) {
		for range n {
			clk.add(time.Hour)
			for _, ua := range readers {
				p.read("/~ada/twtxt.txt", ua)
			}
			p.s.recheckFollowers(ctx)
			p.looks()
		}
	}
	looked := func(what string, amy, bea, zed int) {
		t.Helper()
		if a, b, z := h.count("/amy.txt"), h.count("/bea.txt"), h.count("/zed.txt"); a != amy || b != bea || z != zed {
			t.Errorf("%s: looked at amy %d, bea %d and zed %d times, want %d, %d and %d", what, a, b, z, amy, bea, zed)
		}
	}
	for _, ua := range readers {
		p.read("/~ada/twtxt.txt", ua)
	}
	ada.do("POST", "/api/followers/seen", nil, nil)
	hours(5, readers...)
	ada.wantFollowers("while they read", "amy bea zed?")
	looked("while they read", 6, 6, 6)

	h.feed("amy") // unfollows
	hours(2)
	ada.wantFollowers("two hours later", "amy bea zed?")
	looked("two hours later", 6, 6, 6)
	hours(1)
	ada.wantFollowers("three hours later", "bea zed?")
	looked("three hours later", 7, 7, 6)
	hours(5)
	looked("still silent", 7, 7, 6)
	hours(21)
	looked("a day later", 7, 8, 7)
	ada.wantFollowers("a day later", "bea zed?")
}

// yarnd dates a feed by its last twt, so when its owner unfollows, the
// usual fetches of a feed followed here are told it hasn't changed. The
// look a few hours later reads it whole, once for everyone it follows.
func TestFollowersUnfollowUndated(t *testing.T) {
	p, _, clk, people := syncPod(t)
	ada, bob, ctx := people["ada"], people["bob"], context.Background()
	const bobFeed = "http://pod.test/~bob/twtxt.txt"
	h := newReaderHost(t)
	h.dated["/amy.txt"] = "Thu, 10 Dec 2026 12:05:25 GMT"
	amy := h.feed("amy", adaFeed, bobFeed)
	ada.follow(amy)
	p.sync()
	for _, b := range []*browser{ada, bob} {
		b.do("POST", "/api/followers/seen", nil, nil)
	}
	p.read("/~ada/twtxt.txt", one(amy, "amy"))
	p.read("/~bob/twtxt.txt", one(amy, "amy"))
	ada.wantFollowers("ada at first", "amy")
	bob.wantFollowers("bob at first", "amy")

	h.feed("amy", bobFeed) // unfollows ada, and posts nothing
	clk.add(time.Hour)
	p.sync()
	ada.wantFollowers("after a fetch that says nothing changed", "amy")

	before := h.count("/amy.txt")
	clk.add(silentAfter)
	p.s.recheckFollowers(ctx)
	p.looks()
	ada.wantFollowers("hours later", "")
	bob.wantFollowers("still followed", "amy")
	if n := h.count("/amy.txt") - before; n != 1 {
		t.Errorf("looked at amy's feed %d times, want once", n)
	}

	h.feed("amy") // unfollows bob too, whose requests stopped long ago
	clk.add(recheckEvery + time.Hour)
	p.s.recheckFollowers(ctx)
	p.looks()
	bob.wantFollowers("a day later", "")
}

// A yarnd feed doesn't look changed when its owner follows someone either.
// A request that names one who's new, or had left, has the pod read their
// feed whole, and whoever comes back is among the latest.
func TestFollowersFollowUndated(t *testing.T) {
	for _, list := range []bool{false, true} {
		t.Run(fmt.Sprintf("list=%v", list), func(t *testing.T) {
			p, _, clk, people := syncPod(t)
			ada, ctx := people["ada"], context.Background()
			h := newReaderHost(t)
			h.dated["/amy.txt"] = "Thu, 10 Dec 2026 12:05:25 GMT"
			amy := h.feed("amy")
			ada.follow(amy)
			p.sync()
			tokens := 0
			reads := func() {
				if !list {
					p.read("/~ada/twtxt.txt", one(amy, "amy"))
					return
				}
				tokens++
				p.read("/~ada/twtxt.txt", h.who(fmt.Sprint("t", tokens), fmt.Sprintf(`{"amy":%q}`, amy)))
			}

			h.feed("amy", adaFeed) // follows ada, and posts nothing
			clk.add(time.Hour)
			reads()
			ada.wantFollowers("a first follow", "amy!")

			clk.add(time.Hour)
			p.read("/~ada/twtxt.txt", one(h.feed("bea", adaFeed), "bea"))
			ada.do("POST", "/api/followers/seen", nil, nil)
			ada.wantFollowers("bea is the latest", "bea amy")

			h.feed("amy")
			clk.add(recheckEvery + time.Hour)
			p.s.recheckFollowers(ctx)
			p.looks()
			ada.wantFollowers("amy unfollows", "bea")

			h.feed("amy", adaFeed)
			clk.add(time.Hour)
			reads()
			ada.wantFollowers("amy is back", "amy bea")
			before := h.count("/amy.txt")
			clk.add(2 * time.Hour)
			reads()
			if n := h.count("/amy.txt") - before; n != 0 {
				t.Errorf("looked at amy's feed %d more times once known", n)
			}
		})
	}
}

// Someone who follows and unfollows before the pod reads the line that says
// so was only ever named by requests. Once those stop, a feed that lists
// others but not ada says they left; one that lists no one may hide it, and
// a client that still asks for ada's feed follows her, whatever it lists.
func TestFollowersUnfollowUnlisted(t *testing.T) {
	p, _, clk, people := syncPod(t)
	ada, bob, ctx := people["ada"], people["bob"], context.Background()
	const bobFeed = "http://pod.test/~bob/twtxt.txt"
	h := newReaderHost(t)
	h.dated["/amy.txt"] = "Thu, 10 Dec 2026 12:05:25 GMT"
	amy := one(h.feed("amy", bobFeed), "amy") // followed here
	cat := one(h.feed("cat", "https://old.example/ada.txt"), "cat")
	dan := one(h.feed("dan", "https://x.example/twtxt.txt"), "dan")
	zed := one(h.feed("zed"), "zed")
	ada.follow(h.url + "/amy.txt")
	p.sync()
	for _, ua := range []string{amy, cat, dan, zed} {
		p.read("/~ada/twtxt.txt", ua)
	}
	p.read("/~bob/twtxt.txt", amy)
	for _, b := range []*browser{ada, bob} {
		b.do("POST", "/api/followers/seen", nil, nil)
	}
	ada.wantFollowers("at first", "amy? cat? dan? zed?")

	hours := func(n int) {
		for range n {
			clk.add(time.Hour)
			p.read("/~ada/twtxt.txt", cat)
			p.read("/~bob/twtxt.txt", amy)
			p.s.sweepFollowers(ctx)
			p.s.recheckFollowers(ctx)
			p.looks()
		}
	}
	hours(20)
	ada.wantFollowers("silent for less than a day", "amy? cat? dan? zed?")
	ch, stop := p.s.hub.Subscribe(p.userID("ada"))
	defer stop()
	hours(30)
	ada.wantFollowers("silent for over a day", "cat? zed?")
	bob.wantFollowers("still followed", "amy")
	if _, ok := waitFor(ch, time.Second, func(e events.Event) bool { return e.Name == api.EventFollowers }); !ok {
		t.Error("no followers event")
	}

	p.read("/~ada/twtxt.txt", amy)
	ada.wantFollowers("named again", "amy? cat? zed?")
}

// A follower known by an address that now redirects to a feed the pod has
// is that feed's, not a second follower.
func TestFollowersMovedAway(t *testing.T) {
	p, _, clk, people := syncPod(t)
	ada := people["ada"]
	h := newReaderHost(t)
	p.read("/~ada/twtxt.txt", one(h.feed("amy"), "amy"))
	ada.wantFollowers("at the old address", "amy?!")
	neu := h.page("/new/amy.txt", "# nick = amy\n2026-12-01T10:00:00Z\thello from amy\n")
	h.move("/amy.txt", neu)
	ada.follow(neu)
	p.sync()
	clk.add(recheckEvery + time.Hour)
	p.s.recheckFollowers(context.Background())
	p.looks()
	p.read("/~ada/twtxt.txt", one(neu, "amy"))
	ada.wantFollowers("at both", "amy?!")
}

// A feed whose address redirects for good to another the pod knows as
// its own is followed there from then on, in the feed files too.
func TestFeedMovesToItsOtherAddress(t *testing.T) {
	for _, fresh := range []bool{false, true} {
		t.Run(fmt.Sprintf("fresh=%v", fresh), func(t *testing.T) {
			p, _, clk, people := syncPod(t)
			ada := people["ada"]
			h := newReaderHost(t)
			old := h.url + "/old/amy.txt"
			body := amyFeed(p, old)
			h.page("/old/amy.txt", body)
			amy := h.page("/amy.txt", body)
			ada.follow(amy)
			ada.follow(old)
			p.sync()
			fl := ada.following()
			if len(fl) != 1 || fl[0].Feed.URL != old {
				t.Fatalf("ada follows %+v, want only %s", fl, old)
			}
			id := fl[0].Feed.ID

			want := 1
			if fresh {
				want = 2
				h.page("/amy.txt", body+p.s.now().UTC().Format(time.RFC3339)+"\tFresh\n")
			}
			h.move("/old/amy.txt", amy)
			clk.add(6 * time.Minute)
			p.sync()
			fl = ada.following()
			if len(fl) != 1 || fl[0].Feed.ID != id || fl[0].Feed.URL != amy || fl[0].Attention != "" {
				t.Errorf("ada follows %+v, want only %s, with nothing amiss", fl, amy)
			}
			if got := p.followLine("ada"); got != amy {
				t.Errorf("ada's feed follows %q, want %s", got, amy)
			}
			if tl, _ := ada.all("/api/timeline"); len(tl) != want {
				t.Errorf("%d twts in ada's timeline, want %d", len(tl), want)
			}
			if again := ada.follow(old); again.ID != id {
				t.Errorf("following the old address: feed %d, want %d", again.ID, id)
			}
			ada.wantFollowers("after the move", "amy!")
		})
	}
}

// A follower's server that hangs never holds up the feed.
func TestFollowersDontHoldUpTheFeed(t *testing.T) {
	p, _, _, _ := syncPod(t, func(*config.Config) {})
	release := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer slow.Close()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { p.s.runFollowers(ctx); close(done) }()
	defer func() { close(release); cancel(); <-done }()
	start := time.Now()
	for i := range 3 * followerQueue / 2 {
		if code, _, _ := p.get("/~ada/twtxt.txt", "User-Agent", one(fmt.Sprintf("%s/%d.txt", slow.URL, i), "x")); code != 200 {
			t.Fatal(code)
		}
	}
	if d := time.Since(start); d > 10*time.Second {
		t.Errorf("serving the feed took %v", d)
	}
}

// wrote is a feed at /nick.txt with these twts, each how long ago it was
// written and what it says, and returns its URL.
func (h *readerHost) wrote(p *testPod, nick, meta string, twts ...any) string {
	body := "# nick = " + nick + "\n" + meta
	for i := 0; i < len(twts); i += 2 {
		body += p.s.now().Add(-twts[i].(time.Duration)).UTC().Format(time.RFC3339) + "\t" + twts[i+1].(string) + "\n"
	}
	return h.page("/"+nick+".txt", body)
}

// mentions are the texts in b's Mentions, the unread ones with a "*".
func (b *browser) mentions() string {
	b.p.t.Helper()
	items, _ := b.all("/api/mentions")
	var out []string
	for _, tw := range items {
		s := tw.Snippet
		if !tw.State.Read {
			s += "*"
		}
		out = append(out, s)
	}
	return strings.Join(out, "|")
}

// What someone writes to a person here arrives though no one here follows
// them: their client asks for the person's feed, so the pod reads theirs.
func TestReadersWriteToPeople(t *testing.T) {
	p, _, clk, people := syncPod(t)
	ada, ctx := people["ada"], context.Background()
	h := newReaderHost(t)
	ps := newPushService(t)
	if code, prob := ada.do("POST", "/api/push/subscriptions", ps.registration("/push/ada"), nil); code != 204 {
		t.Fatalf("subscribe: %d %v", code, prob)
	}
	want := func(what, mentions string, pushes ...string) {
		t.Helper()
		if got := ada.mentions(); got != mentions {
			t.Errorf("%s: ada's mentions %q, want %q", what, got, mentions)
		}
		var got []string
		for _, d := range ps.take(p) {
			got = append(got, d.n.Title)
		}
		if strings.Join(got, "|") != strings.Join(pushes, "|") {
			t.Errorf("%s: pushed %q, want %q", what, got, pushes)
		}
	}
	const at = "@<ada " + adaFeed + "> "
	kept := func(u string) bool {
		_, err := p.st.FeedByNorm(ctx, u)
		return err == nil
	}

	// Zed's feed says nothing of ada, so the pod doesn't keep it.
	hers := ada.post(api.PostRequest{Text: "Anyone up for a walk?"})
	zed := h.wrote(p, "zed", "", time.Hour, "Good morning")
	p.read("/~ada/twtxt.txt", one(zed, "zed"))
	want("zed wrote to no one", "")
	if kept(zed) {
		t.Error("the pod keeps the feed of one who wrote to no one here")
	}

	// He answers her, with no mention, and his client asks again.
	clk.add(time.Hour)
	h.wrote(p, "zed", "", 2*time.Hour, "Good morning", 5*time.Minute, "(#"+hers.Hash+") Me!")
	p.read("/~ada/twtxt.txt", one(zed, "zed"))
	want("zed answers", "Me!*", "zed replied")
	ada.wantFollowers("and is still unconfirmed", "zed?!")
	if tl, _ := ada.all("/api/timeline"); len(tl) != 1 {
		t.Errorf("%d twts in ada's timeline, want only her own", len(tl))
	}

	// Then he mentions her. The feed is the pod's now, and read like any,
	// but no more than once an hour.
	clk.add(time.Hour)
	h.wrote(p, "zed", "", 3*time.Hour, "Good morning", 65*time.Minute, "(#"+hers.Hash+") Me!", 10*time.Minute, at+"where to?")
	p.read("/~ada/twtxt.txt", one(zed, "zed"))
	want("zed mentions her", "@ada where to?*|Me!*", "zed mentioned you")
	n := h.count("/zed.txt")
	clk.add(20 * time.Minute)
	p.read("/~ada/twtxt.txt", one(zed, "zed"))
	if got := h.count("/zed.txt"); got != n {
		t.Errorf("read zed's feed %d more times within the hour", got-n)
	}

	// He takes one back.
	clk.add(time.Hour)
	h.wrote(p, "zed", "", 5*time.Hour, "Good morning", 90*time.Minute, at+"where to?")
	p.read("/~ada/twtxt.txt", one(zed, "zed"))
	if got := ada.mentions(); strings.Contains(got, "Me!") {
		t.Errorf("deleted, and still in ada's mentions: %q", got)
	}
	ps.take(p)
}

// One the pod reads for the first time has a past. What they wrote to
// someone here in the last day is news, in the last week is unread, and
// before that is only there.
func TestReadersPast(t *testing.T) {
	const at = "@<ada " + adaFeed + "> "
	for _, list := range []bool{false, true} {
		t.Run(fmt.Sprintf("list=%v", list), func(t *testing.T) {
			p, _, _, people := syncPod(t)
			ada := people["ada"]
			h := newReaderHost(t)
			ps := newPushService(t)
			ada.do("POST", "/api/push/subscriptions", ps.registration("/push/ada"), nil)
			ch, stop := p.s.hub.Subscribe(p.userID("ada"))
			defer stop()
			amy := h.wrote(p, "amy", "# follow = ada "+adaFeed+"\n", 30*24*time.Hour, at+"a month ago", 50*time.Hour, at+"two days ago", time.Hour, at+"an hour ago")
			ua := one(amy, "amy")
			if list {
				ua = h.who("t1", fmt.Sprintf(`{"amy":%q}`, amy))
			}
			p.read("/~ada/twtxt.txt", ua)
			if got, want := ada.mentions(), "@ada an hour ago*|@ada two days ago*|@ada a month ago"; got != want {
				t.Errorf("mentions %q, want %q", got, want)
			}
			if got := ps.take(p); len(got) != 1 || got[0].n.Title != "amy mentioned you" || !strings.Contains(got[0].n.Body, "an hour ago") {
				t.Errorf("pushed %+v, want the one of an hour ago", got)
			}
			if e, ok := waitFor(ch, time.Second, func(e events.Event) bool { return e.Name == api.EventMention }); !ok || !strings.Contains(e.Data.(api.Mention).Raw, "an hour ago") {
				t.Errorf("heard %+v", e)
			}
		})
	}
}

// A feed that's followed here is fetched anyway, and one that asks to be
// read less often is. Neither is read when its owner's client asks.
func TestReadersReadElsewhere(t *testing.T) {
	p, _, clk, people := syncPod(t)
	ada, bob := people["ada"], people["bob"]
	h := newReaderHost(t)
	amy := h.feed("amy", adaFeed)
	bob.follow(amy)
	p.sync()
	slow := h.wrote(p, "slow", "# refresh = 86400\n# follow = ada "+adaFeed+"\n", time.Hour, "hello")
	p.read("/~ada/twtxt.txt", one(amy, "amy"))
	p.read("/~ada/twtxt.txt", one(slow, "slow"))
	ada.wantFollowers("at first", "amy! slow!")
	a, s := h.count("/amy.txt"), h.count("/slow.txt")
	for range 3 {
		clk.add(time.Hour)
		p.read("/~ada/twtxt.txt", one(amy, "amy"))
		p.read("/~ada/twtxt.txt", one(slow, "slow"))
	}
	if n := h.count("/amy.txt") - a; n != 0 {
		t.Errorf("read a feed followed here %d times", n)
	}
	if n := h.count("/slow.txt") - s; n != 0 {
		t.Errorf("read a feed that asks for once a day %d times in three hours", n)
	}
}
