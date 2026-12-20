package server

import (
	"context"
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
	agents map[string]string
	tokens map[string]string // token: the list
}

func newReaderHost(t *testing.T) *readerHost {
	h := &readerHost{files: map[string]string{}, hits: map[string]int{}, agents: map[string]string{}, tokens: map[string]string{}}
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
		body, ok := h.files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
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

func (h *readerHost) who(token, list string) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.tokens[token] = list
	return fmt.Sprintf("yarnd/0.16 (~%s/whoFollows?followers=2&token=%s; contact=%s/support)", h.url, token, h.url)
}

func (h *readerHost) count(path string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.hits[path]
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

	// Seen, and the same follower again: no news, and no second look.
	if code, _ := ada.do("POST", "/api/followers/seen", nil, nil); code != 204 {
		t.Errorf("seen: %d", code)
	}
	clk.add(2 * time.Hour)
	p.read("/~ada/twtxt.txt", one(zed, "zed"))
	ada.wantFollowers("once seen", "zed? amy")
	if n := h.count("/zed.txt"); n != 1 {
		t.Errorf("looked at zed's feed %d times", n)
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

// The pod looks again, once a week, at the followers whose feeds no one
// here follows: that's how it learns they stopped, or started saying so.
func TestFollowersRecheck(t *testing.T) {
	p, _, clk, people := syncPod(t)
	ada := people["ada"]
	ctx := context.Background()
	h := newReaderHost(t)
	week := func() {
		clk.add(recheckEvery + time.Hour)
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
