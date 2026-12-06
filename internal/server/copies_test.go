package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"git.mills.io/fastidious/twtxter/twtxt"

	"git.mills.io/fastidious/twtxter-web/internal/api"
)

// copyHost serves david's feed at /david/twtxt.txt, and at / by a
// temporary redirect, as a site whose front page is the feed does. It
// also serves a feed that took david's header and one of his twts, and
// eric's, which answers david at the redirecting address.
type copyHost struct {
	url, own string
	base     time.Time
	mu       sync.Mutex
	twts     []string // david's lines
	hashes   map[string]string
}

func newCopyHost(t *testing.T) *copyHost {
	h := &copyHost{base: time.Now().UTC().Truncate(time.Second), hashes: map[string]string{}}
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	h.url, h.own = srv.URL, srv.URL+"/david/twtxt.txt"
	h.post(-2*time.Hour, "smol talk it is!")
	h.post(-time.Hour, "Another twt")
	head := "# nick = david\n# url = " + h.own + "\n"
	mux.HandleFunc("/david/twtxt.txt", func(w http.ResponseWriter, r *http.Request) {
		h.mu.Lock()
		defer h.mu.Unlock()
		_, _ = fmt.Fprint(w, head+strings.Join(h.twts, "\n")+"\n")
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		http.Redirect(w, r, h.own, http.StatusFound)
	})
	impostor := head + h.twts[0] + "\n" + twtxt.FormatTwtLine(h.base.Add(-30*time.Minute), "Not david at all") + "\n"
	mux.HandleFunc("/impostor.txt", func(w http.ResponseWriter, r *http.Request) { _, _ = fmt.Fprint(w, impostor) })
	eric := "# nick = eric\n# url = " + srv.URL + "/eric.txt\n" +
		twtxt.FormatTwtLine(h.base.Add(-90*time.Minute), "(#"+h.hashes["smol talk it is!"]+") @<david "+srv.URL+"> More forks, smaller branches") + "\n"
	mux.HandleFunc("/eric.txt", func(w http.ResponseWriter, r *http.Request) { _, _ = fmt.Fprint(w, eric) })
	return h
}

// post adds a twt to david's feed, d from the start.
func (h *copyHost) post(d time.Duration, text string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	at := h.base.Add(d)
	h.hashes[text], _ = twtxt.Hash(h.own, at, text)
	h.twts = append(h.twts, twtxt.FormatTwtLine(at, text))
}

func (b *browser) following() []api.FollowItem {
	b.p.t.Helper()
	var items []api.FollowItem
	if code, prob := b.do("GET", "/api/following", nil, &items); code != 200 {
		b.p.t.Fatalf("following: %d %v", code, prob)
	}
	return items
}

// timelineCounts counts each twt in someone's timeline, by text.
func (b *browser) timelineCounts() map[string]int {
	b.p.t.Helper()
	tl, _ := b.all("/api/timeline")
	out := map[string]int{}
	for _, tw := range tl {
		out[tw.Raw]++
	}
	return out
}

// The same feed followed at two addresses, one redirecting to the other,
// is one feed: each twt shows once, its followers follow it at the address
// it gives as its own, in their feed files too, with their read marks and
// bookmarks, and its other address reaches it from then on.
func TestCopiesMerge(t *testing.T) {
	p, _, _, people := syncPod(t)
	ada, bob := people["ada"], people["bob"]
	h := newCopyHost(t)

	front := ada.follow(h.url+"/", "dw")
	bob.follow(h.url + "/")
	p.sync()
	if got := ada.timelineCounts(); len(got) != 2 {
		t.Fatalf("ada's timeline at the front address: %v", got)
	}
	smol, another := h.hashes["smol talk it is!"], h.hashes["Another twt"]
	if code, prob := ada.do("PUT", "/api/twts/"+another+"/bookmark", nil, nil); code != 204 {
		t.Fatalf("bookmark: %d %v", code, prob)
	}
	if code, prob := ada.do("DELETE", "/api/twts/"+smol+"/read", nil, nil); code != 204 {
		t.Fatalf("mark unread: %d %v", code, prob)
	}

	own := ada.follow(h.own)
	if own.ID == front.ID {
		t.Fatal("the feed's own address is the same feed before either is fetched")
	}
	p.sync()

	for nick, b := range map[string]*browser{"ada": ada, "bob": bob} {
		got := b.timelineCounts()
		if len(got) != 2 || got["smol talk it is!"] != 1 || got["Another twt"] != 1 {
			t.Errorf("%s's timeline: %v, want each of david's twts once", nick, got)
		}
		fl := b.following()
		if len(fl) != 1 || fl[0].Feed.ID != own.ID || fl[0].Feed.URL != h.own {
			t.Errorf("%s follows %+v, want only %s", nick, fl, h.own)
		}
		_, _, body := p.get("/~" + nick + "/twtxt.txt")
		var follows []string
		for _, l := range strings.Split(body, "\n") {
			if strings.HasPrefix(l, "# follow ") {
				follows = append(follows, l)
			}
		}
		if len(follows) != 1 || !strings.HasSuffix(follows[0], " "+h.own) {
			t.Errorf("%s's feed follows %q, want only %s", nick, follows, h.own)
		}
	}
	tl, _ := ada.all("/api/timeline")
	for _, tw := range tl {
		switch tw.Hash {
		case smol:
			if tw.State.Read {
				t.Error("the twt ada marked unread is read again")
			}
		case another:
			if !tw.State.Bookmarked {
				t.Error("ada's bookmark is gone")
			}
		}
	}

	// The front address is another of the feed's: following it again, or
	// looking at it, is the feed, and a mention of it names the feed.
	if again := ada.follow(h.url + "/"); again.ID != own.ID {
		t.Errorf("following the front address again: feed %d, want %d", again.ID, own.ID)
	}
	var f api.Feed
	if code, prob := ada.do("POST", "/api/feeds/lookup", api.LookupRequest{URL: h.url + "/"}, &f); code != 200 || f.ID != own.ID {
		t.Errorf("looking at the front address: %d %v, feed %d, want %d", code, prob, f.ID, own.ID)
	}
	if fl := ada.following(); len(fl) != 1 {
		t.Errorf("ada follows %d feeds after following the front address again", len(fl))
	}
	ada.follow(h.url + "/eric.txt")
	p.sync()
	tl, _ = ada.all("/api/timeline")
	var answered bool
	for _, tw := range tl {
		if strings.Contains(tw.Raw, "More forks") {
			answered = true
			if len(tw.To) != 1 || tw.To[0].ID != own.ID {
				t.Errorf("eric's answer is to %+v, want david's feed %d", tw.To, own.ID)
			}
		}
	}
	if !answered {
		t.Error("eric's answer isn't in ada's timeline")
	}

	// A feed that took david's header and one of his twts isn't a copy.
	imp := ada.follow(h.url + "/impostor.txt")
	p.sync()
	if fl := ada.following(); len(fl) != 3 {
		t.Errorf("ada follows %d feeds, want david, eric and the impostor apart", len(fl))
	}
	if imp.ID == own.ID {
		t.Error("the impostor merged into david's feed")
	}
}

// Copies that differ while one has fetched a new twt and the other
// hasn't yet merge once both have it.
func TestCopiesMergeOnceAlike(t *testing.T) {
	p, _, clk, people := syncPod(t)
	ada := people["ada"]
	h := newCopyHost(t)

	ada.follow(h.url + "/")
	p.sync()
	h.post(-time.Minute, "Fresh")
	own := ada.follow(h.own)
	p.sync()
	if fl := ada.following(); len(fl) != 2 {
		t.Fatalf("ada follows %d feeds while the copies differ, want 2", len(fl))
	}

	clk.add(6 * time.Minute)
	p.sync()
	fl := ada.following()
	if len(fl) != 1 || fl[0].Feed.ID != own.ID {
		t.Fatalf("ada follows %+v once the copies are alike, want only %s", fl, h.own)
	}
	if got := ada.timelineCounts(); len(got) != 3 || got["Fresh"] != 1 || got["smol talk it is!"] != 1 {
		t.Errorf("ada's timeline: %v", got)
	}
}
