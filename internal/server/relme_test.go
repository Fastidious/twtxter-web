package server

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"git.mills.io/fastidious/twtxter-web/internal/api"
	"git.mills.io/fastidious/twtxter-web/internal/store"
)

// A profile's link is verified while its page links back with rel="me",
// whatever the person says of it, and a page that's down keeps it a while.
func TestVerifiedLinks(t *testing.T) {
	p, _, clk, people := syncPod(t)
	ada, bob := people["ada"], people["bob"]
	var body atomic.Value
	var status, asked atomic.Int64
	body.Store("<p>Nothing yet")
	status.Store(200)
	page := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		w.Header().Set("Content-Type", "text/html")
		w.WriteHeader(int(status.Load()))
		_, _ = fmt.Fprint(w, body.Load())
	}))
	t.Cleanup(page.Close)
	p.s.relmes.f.Client = page.Client()
	ctx := context.Background()
	// work does the checks asked for, and returns how many there were.
	work := func() (n int) {
		for {
			select {
			case u := <-p.s.relmes.queue:
				p.s.checkRelme(ctx, u)
				p.s.relmes.pending.Delete(u)
				n++
			default:
				return n
			}
		}
	}
	link := page.URL + "/about?a=1&b=2"
	save := func(b *browser) {
		t.Helper()
		var out api.Profile
		if code, prob := b.do("PUT", "/api/me/profile", api.Profile{Links: []api.Link{
			{Title: "Home", URL: link, Verified: true}, {Title: "Capsule", URL: "gemini://ada.example/", Verified: true},
		}}, &out); code != 200 {
			t.Fatalf("profile: %d %v", code, prob)
		}
		if len(out.Links) != 2 || out.Links[0].Verified || out.Links[1].Verified {
			t.Fatalf("verified on their word: %+v", out.Links)
		}
	}
	sealed := func(nick string) bool {
		t.Helper()
		var f api.Feed
		if code, prob := bob.do("GET", "/api/public/users/"+nick, nil, &f); code != 200 || len(f.Links) != 2 {
			t.Fatalf("%s: %d %v %+v", nick, code, prob, f)
		}
		return f.Links[0].Verified
	}

	save(ada)
	if n := work(); n != 1 {
		t.Fatalf("%d checks after saving, want the https link's", n)
	}
	if sealed("ada") || work() != 0 {
		t.Error("verified by a page that doesn't link back, or checked again at once")
	}

	// The tag goes in. Settings looks again in a minute, a visitor in a day.
	body.Store(`<link rel="me" href="http://pod.test/~ada">`)
	clk.add(2 * time.Minute)
	if sealed("ada"); work() != 0 {
		t.Error("a visitor's look checked again after two minutes")
	}
	events, stop := p.s.hub.Subscribe(2)
	defer stop()
	ada.do("GET", "/api/me/profile", nil, nil)
	if work() != 1 || !sealed("ada") {
		t.Error("the page links back, but the link isn't verified")
	}
	select {
	case e := <-events:
		if e.Name != api.EventFeedStatus {
			t.Errorf("event %s", e.Name)
		}
	default:
		t.Error("nobody was told of the seal")
	}

	// It names ada, not whoever else links it.
	save(bob)
	work()
	if sealed("bob") {
		t.Error("bob's link is verified by ada's page")
	}

	// Down, it stands for 30 days.
	status.Store(503)
	clk.add(8 * 24 * time.Hour)
	sealed("ada")
	if work() != 1 || !sealed("ada") {
		t.Error("a page down for a moment lost its seal")
	}
	clk.add(23 * 24 * time.Hour)
	if sealed("ada") {
		t.Error("verified by a page down for a month")
	}
	work()
	status.Store(200)
	clk.add(25 * time.Hour)
	sealed("ada")
	if work(); !sealed("ada") {
		t.Error("the page is back, but not the seal")
	}
	// Gone is gone.
	status.Store(404)
	clk.add(8 * 24 * time.Hour)
	sealed("ada")
	if work(); sealed("ada") {
		t.Error("verified by a page that's gone")
	}
}

// A feed elsewhere is known by where it's fetched, not by what its "# url"
// says.
func TestVerifiedLinksElsewhere(t *testing.T) {
	p, _, _, _ := syncPod(t)
	f := store.Feed{URL: "https://mallory.example/twtxt.txt", HashURL: "https://ada.example/twtxt.txt", Links: []store.Link{{URL: "https://site.example/"}}}
	ctx := context.Background()
	now := p.s.now().UnixMilli()
	check := func(me string, want bool) {
		t.Helper()
		if err := p.s.st.PutLinkMe(ctx, store.LinkMe{URL: "https://site.example/", Mes: []string{me}, CheckedAt: now, OKAt: now}); err != nil {
			t.Fatal(err)
		}
		ls, err := p.s.links(ctx, f)
		if err != nil || len(ls) != 1 || ls[0].Verified != want {
			t.Errorf("%s: %+v, %v; want %v", me, ls, err, want)
		}
	}
	check("https://ada.example/twtxt.txt", false)
	check("https://mallory.example/", true)
}
