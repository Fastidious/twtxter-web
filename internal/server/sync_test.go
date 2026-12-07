package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"git.mills.io/fastidious/twtxter/fixtures"
	"git.mills.io/fastidious/twtxter/twtxt"

	"git.mills.io/fastidious/twtxter-web/internal/api"
	"git.mills.io/fastidious/twtxter-web/internal/config"
)

// fixtureHost serves twtxter's fixture feeds and counts the fetches.
type fixtureHost struct {
	fx   *fixtures.Server
	url  string
	mu   sync.Mutex
	hits map[string]int
}

func newFixtureHost(t *testing.T, meURL string, now time.Time) *fixtureHost {
	h := &fixtureHost{hits: map[string]int{}}
	var fx atomic.Pointer[fixtures.Server]
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.mu.Lock()
		h.hits[r.URL.Path]++
		h.mu.Unlock()
		fx.Load().Handler().ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	h.url = srv.URL
	h.fx = fixtures.New(srv.URL, meURL, now)
	fx.Store(h.fx)
	return h
}

func (h *fixtureHost) feed(id string) string { return h.fx.URL(id) }

func (h *fixtureHost) counts() map[string]int {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := map[string]int{}
	for k, v := range h.hits {
		out[k] = v
	}
	return out
}

// clock is a time the test moves.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time      { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) add(d time.Duration) { c.mu.Lock(); c.t = c.t.Add(d); c.mu.Unlock() }

// syncPod is a pod that may fetch from loopback, with ada, bob and carol
// on it, and twtxter's fixtures to follow.
func syncPod(t *testing.T, opts ...func(*config.Config)) (*testPod, *fixtureHost, *clock, map[string]*browser) {
	clk := &clock{t: time.Now().Truncate(time.Second)}
	fx := newFixtureHost(t, "http://pod.test/~ada/twtxt.txt", clk.now())
	p := newPod(t, t.TempDir(), append([]func(*config.Config){func(c *config.Config) {
		c.Fetch.AllowPrivate = []string{"127.0.0.0/8"}
		c.Sync.Interval = config.Duration{Duration: 5 * time.Minute}
	}}, opts...)...)
	p.s.now = clk.now
	p.s.sync.SetClock(clk.now)

	people := map[string]*browser{"ada": p.browser()}
	if code, prob := people["ada"].do("POST", "/api/setup", api.SetupRequest{Token: p.setupToken(), Nick: "ada", Password: "adas password"}, nil); code != 200 {
		t.Fatalf("setup: %d %v", code, prob)
	}
	for _, nick := range []string{"bob", "carol"} {
		var inv api.Invite
		if code, prob := people["ada"].do("POST", "/api/me/invites", nil, &inv); code != 201 {
			t.Fatalf("invite: %d %v", code, prob)
		}
		b := p.browser()
		code, prob := b.do("POST", "/api/join", api.JoinRequest{Code: inv.URL[strings.LastIndex(inv.URL, "/")+1:], Nick: nick, Password: nick + "s password"}, nil)
		if code != 200 {
			t.Fatalf("join %s: %d %v", nick, code, prob)
		}
		people[nick] = b
	}
	return p, fx, clk, people
}

func (b *browser) follow(url string, nick ...string) api.FeedRef {
	b.p.t.Helper()
	var ref api.FeedRef
	req := api.FollowRequest{URL: url}
	if len(nick) > 0 {
		req.Nick = nick[0]
	}
	if code, prob := b.do("POST", "/api/follows", req, &ref); code != 201 {
		b.p.t.Fatalf("follow %s: %d %v", url, code, prob)
	}
	return ref
}

func (p *testPod) sync() {
	p.t.Helper()
	if _, err := p.s.sync.RunOnce(context.Background()); err != nil {
		p.t.Fatal(err)
	}
}

// Each feed is fetched once per interval, however many people here follow
// it, and its User-Agent says who they are.
func TestSyncFetchesOncePerInterval(t *testing.T) {
	p, fx, clk, people := syncPod(t)
	ada, bob, carol := people["ada"], people["bob"], people["carol"]
	for _, id := range []string{"prologic", "movq", "lyse", "xuu", "bender"} {
		ada.follow(fx.feed(id))
	}
	for _, id := range []string{"prologic", "movq", "newsbot"} {
		bob.follow(fx.feed(id))
	}
	carol.follow(fx.feed("lyse"))
	carol.follow(fx.feed("ghost"))
	// carol keeps her follows to herself.
	carolUser, _ := p.st.UserByNick(context.Background(), "carol")
	if err := p.st.SetFollowsPublic(context.Background(), carolUser.ID, false); err != nil {
		t.Fatal(err)
	}

	p.sync()
	want := map[string]int{}
	for _, id := range []string{"prologic", "movq", "lyse", "xuu", "bender", "newsbot", "ghost"} {
		path := strings.TrimPrefix(fx.feed(id), fx.url)
		want[path] = 1
	}
	got := fx.counts()
	for path, n := range want {
		if got[path] != n {
			t.Errorf("%s fetched %d times, want %d (all: %v)", path, got[path], n, got)
		}
	}

	// Within the interval nothing is fetched again; after it, each once more.
	p.sync()
	clk.add(2 * time.Minute)
	p.sync()
	for path := range want {
		if n := fx.counts()[path]; n != 1 {
			t.Errorf("%s fetched %d times within the interval", path, n)
		}
	}
	clk.add(4 * time.Minute)
	p.sync()
	got = fx.counts()
	for path := range want {
		switch {
		case strings.Contains(path, "ghost"): // failing: backing off
		case strings.Contains(path, "prologic"): // "# refresh = 600": every 10 minutes
			if got[path] != 1 {
				t.Errorf("%s fetched %d times before its refresh, want 1", path, got[path])
			}
		case got[path] != 2:
			t.Errorf("%s fetched %d times after the interval, want 2", path, got[path])
		}
	}
	clk.add(5 * time.Minute)
	p.sync()
	if n := fx.counts()[strings.TrimPrefix(fx.feed("prologic"), fx.url)]; n != 2 {
		t.Errorf("prologic fetched %d times after its refresh, want 2", n)
	}

	// One public follower: they're named. Several: a whoFollows link.
	// None who say so: only the client.
	ua := func(id string) twtxt.UserAgentInfo {
		t.Helper()
		raw := fx.fx.UserAgent(strings.TrimPrefix(fx.feed(id), fx.url))
		if !strings.HasPrefix(raw, "twtxter-web/test") {
			t.Fatalf("%s: User-Agent %q", id, raw)
		}
		info, _ := twtxt.ParseUserAgent(raw)
		return info
	}
	if i := ua("xuu"); i.Nick != "ada" || i.URL != "http://pod.test/~ada/twtxt.txt" {
		t.Errorf("one follower: %+v", i)
	}
	if i := ua("lyse"); i.Nick != "ada" { // carol follows too, privately
		t.Errorf("one public follower and a private one: %+v", i)
	}
	if raw := fx.fx.UserAgent(strings.TrimPrefix(fx.feed("ghost"), fx.url)); raw != "twtxter-web/test" {
		t.Errorf("only a private follower: %q", raw)
	}
	multi := ua("prologic")
	if multi.WhoFollow == "" || multi.Contact != "http://pod.test" {
		t.Fatalf("two followers: %+v", multi)
	}

	// The whoFollows link names them, until it expires.
	u, _ := url.Parse(multi.WhoFollow)
	if u.Host != "pod.test" || u.Path != "/whoFollows" {
		t.Fatalf("whoFollows URL %q", multi.WhoFollow)
	}
	var who map[string]string
	anon := p.browser()
	if code, _ := anon.do("GET", "/whoFollows?"+u.RawQuery, nil, &who, "Accept", "application/json"); code != 200 {
		t.Fatalf("whoFollows: %d", code)
	}
	if len(who) != 2 || who["ada"] != "http://pod.test/~ada/twtxt.txt" || who["bob"] != "http://pod.test/~bob/twtxt.txt" {
		t.Errorf("whoFollows = %v", who)
	}
	if code, _ := anon.do("GET", "/whoFollows?token=nope", nil, nil); code != 404 {
		t.Errorf("a made-up token: %d", code)
	}
	clk.add(25 * time.Hour)
	if code, _ := anon.do("GET", "/whoFollows?"+u.RawQuery, nil, nil); code != 404 {
		t.Errorf("a day-old token: %d, want 404", code)
	}
}

// What the pod fetched reads back as each person's timeline, mentions,
// threads and feeds, with their own read state.
func TestReads(t *testing.T) {
	p, fx, _, people := syncPod(t)
	ada, bob := people["ada"], people["bob"]
	for _, f := range fixtures.Follows {
		ada.follow(fx.feed(f[1]), f[0])
	}
	bob.follow(fx.feed("movq"))
	p.sync()

	var tl api.Page[api.Twt]
	ada.do("GET", "/api/timeline", nil, &tl)
	if len(tl.Items) != 30 || tl.Next == "" {
		t.Fatalf("timeline: %d twts, next %q", len(tl.Items), tl.Next)
	}
	for i := 1; i < len(tl.Items); i++ {
		if tl.Items[i].CreatedAt > tl.Items[i-1].CreatedAt {
			t.Fatalf("timeline out of order at %d", i)
		}
	}
	var more api.Page[api.Twt]
	ada.do("GET", "/api/timeline?before="+url.QueryEscape(tl.Next), nil, &more)
	if len(more.Items) == 0 || more.Items[0].Hash == tl.Items[29].Hash {
		t.Fatalf("second page: %d twts", len(more.Items))
	}

	// The two xuus are told apart.
	xuus := map[string]bool{}
	for _, tw := range append(tl.Items, more.Items...) {
		if tw.Feed.Nick == "xuu" {
			if !tw.Feed.Ambiguous {
				t.Errorf("xuu not marked ambiguous: %+v", tw.Feed)
			}
			xuus[tw.Feed.Handle] = true
		}
	}
	if len(xuus) != 2 {
		t.Errorf("xuu handles: %v", xuus)
	}

	// The fixtures mention ada: her mentions, recent ones unread.
	var mentions api.Page[api.Twt]
	ada.do("GET", "/api/mentions", nil, &mentions)
	if len(mentions.Items) == 0 {
		t.Fatal("no mentions")
	}
	var counts api.Counts
	ada.do("GET", "/api/counts", nil, &counts)
	if counts.Mentions == 0 || counts.Timeline == 0 {
		t.Errorf("counts after the first fetch: %+v (recent mentions stay unread)", counts)
	}

	// The deep thread: a tree, its start at depth 0.
	var deep *api.Twt
	for i, tw := range append(tl.Items, more.Items...) {
		if tw.ReplyCount >= 3 && tw.Parent == "" {
			deep = &append(tl.Items, more.Items...)[i]
			break
		}
	}
	if deep == nil {
		t.Fatal("no thread with replies")
	}
	var th api.Thread
	ada.do("GET", "/api/threads/"+deep.Hash, nil, &th)
	if th.Root != deep.Hash || th.Nodes[0].Hash != deep.Hash || th.Nodes[0].Depth != 0 || th.Size != deep.ReplyCount+1 {
		t.Errorf("thread of %s (%d replies): root %s, %d nodes, size %d", deep.Hash, deep.ReplyCount, th.Root, len(th.Nodes), th.Size)
	}

	// Reading a twt is ada's, not bob's.
	var one api.Twt
	movqTwt := ""
	for _, tw := range tl.Items {
		if tw.Feed.Nick == "movq" && !tw.State.Read {
			movqTwt = tw.Hash
		}
	}
	if movqTwt == "" {
		// Everything old is read; make one unread to check with.
		ada.do("DELETE", "/api/twts/"+tl.Items[0].Hash+"/read", nil, nil)
		movqTwt = tl.Items[0].Hash
	}
	ada.do("PUT", "/api/twts/"+movqTwt+"/read", nil, nil)
	ada.do("GET", "/api/twts/"+movqTwt, nil, &one)
	if !one.State.Read {
		t.Errorf("ada's read twt isn't read")
	}
	var before, after api.Counts
	ada.do("GET", "/api/counts", nil, &before)
	ada.do("POST", "/api/read", map[string]string{"view": "mentions"}, nil)
	ada.do("GET", "/api/counts", nil, &after)
	if after.Mentions != 0 || before.Mentions == 0 {
		t.Errorf("marking mentions read: %d → %d", before.Mentions, after.Mentions)
	}

	// A feed page and its card.
	var feed api.Feed
	ada.do("GET", "/api/feeds/"+strconv.FormatInt(tl.Items[0].Feed.ID, 10), nil, &feed)
	if feed.Twts == 0 || feed.Followers == 0 || feed.Sub != "follow" {
		t.Errorf("feed page: %+v", feed)
	}
	var fl []api.FollowItem
	ada.do("GET", "/api/following", nil, &fl)
	if len(fl) != len(fixtures.Follows) {
		t.Errorf("following %d, want %d", len(fl), len(fixtures.Follows))
	}
	statuses := map[string]string{}
	for _, it := range fl {
		statuses[it.Feed.Nick] = it.Status + it.Attention
	}
	if statuses["ghost"] != "gone" {
		t.Errorf("following statuses: %v", statuses)
	}

	// Bob, following only movq, sees only movq.
	var btl api.Page[api.Twt]
	bob.do("GET", "/api/timeline", nil, &btl)
	for _, tw := range btl.Items {
		if tw.Feed.Nick != "movq" {
			t.Fatalf("bob's timeline has %s", tw.Feed.Nick)
		}
	}

	// New twts arrive once: a later fetch brings only what's new, and bob's
	// open streams hear of it.
	ctx := context.Background()
	bobUser, _ := p.st.UserByNick(ctx, "bob")
	events, stop := p.s.hub.Subscribe(bobUser.ID)
	defer stop()
	movq := btl.Items[0].Feed.ID
	fx.fx.AddTwt("movq", time.Now(), "Fresh off the press")
	p.s.sync.FetchSoon(ctx, movq)
	p.sync()
	bob.do("GET", "/api/timeline", nil, &btl)
	if btl.Items[0].Raw != "Fresh off the press" || btl.Items[0].State.Read {
		t.Errorf("newest for bob: %q read=%v", btl.Items[0].Raw, btl.Items[0].State.Read)
	}
	heard := func() (news int) {
		for {
			select {
			case e := <-events:
				if e.Name == api.EventTwtsNew {
					news += e.Data.(api.TwtsNew).Count
				}
			default:
				return news
			}
		}
	}
	if n := heard(); n != 1 {
		t.Errorf("bob heard of %d new twts, want 1", n)
	}
	// Muted, movq's twts go unannounced.
	if code, prob := bob.do("PUT", "/api/mutes/"+strconv.FormatInt(movq, 10), nil, nil); code != 204 {
		t.Fatalf("mute: %d %v", code, prob)
	}
	fx.fx.AddTwt("movq", time.Now().Add(time.Second), "Nobody hears this")
	p.s.sync.FetchSoon(ctx, movq)
	p.sync()
	if n := heard(); n != 0 {
		t.Errorf("bob heard of %d new twts from a feed he muted", n)
	}
	// Hiding bots, a bot's twts go unannounced: his timeline won't show them.
	bot := bob.follow(fx.feed("newsbot"))
	p.sync()
	heard()
	if code, prob := bob.do("PUT", "/api/me/settings", map[string]bool{"hideBots": true}, nil); code != 200 {
		t.Fatalf("settings: %d %v", code, prob)
	}
	fx.fx.AddTwt("newsbot", time.Now().Add(2*time.Second), "Hidden headline")
	p.s.sync.FetchSoon(ctx, bot.ID)
	p.sync()
	if n := heard(); n != 0 {
		t.Errorf("bob heard of %d new twts from a bot while hiding bots", n)
	}
	if code, prob := bob.do("PUT", "/api/me/settings", map[string]bool{"hideBots": false}, nil); code != 200 {
		t.Fatalf("settings: %d %v", code, prob)
	}
	fx.fx.AddTwt("newsbot", time.Now().Add(3*time.Second), "Shown headline")
	p.s.sync.FetchSoon(ctx, bot.ID)
	p.sync()
	if n := heard(); n != 1 {
		t.Errorf("bob heard of %d new twts from a bot, want 1", n)
	}
}
