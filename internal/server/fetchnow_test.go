package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"git.mills.io/fastidious/twtxter/twtxt"

	"git.mills.io/fastidious/twtxter-web/internal/api"
)

// An admin fetches a failing feed at once instead of waiting out its
// backoff: a failure counts like any other, and once the feed answers it
// is back on the usual interval.
func TestFetchNow(t *testing.T) {
	p, _, clk, people := syncPod(t)
	ada, bob := people["ada"], people["bob"]
	p.s.limits = newLimiter() // one address plays everyone here

	var blocked atomic.Bool
	var hits atomic.Int32
	blocked.Store(true)
	line := twtxt.FormatTwtLine(clk.now().Add(-time.Hour), "Hello again")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if blocked.Load() {
			http.Error(w, "no robots", http.StatusForbidden)
			return
		}
		_, _ = fmt.Fprint(w, "# nick = shy\n"+line+"\n")
	}))
	t.Cleanup(srv.Close)

	ref := bob.follow(srv.URL + "/twtxt.txt")
	p.sync()
	failing := func() []api.FailingFeed {
		t.Helper()
		var out []api.FailingFeed
		code, prob := ada.do("GET", "/api/admin/feeds", nil, &out)
		expect(t, "failing feeds", code, prob, 200, "")
		return out
	}
	if ff := failing(); len(ff) != 1 || ff[0].ID != ref.ID || ff[0].Status != "error" || ff[0].Failures != 1 {
		t.Fatalf("after the first fetch: %+v", ff)
	}

	path := "/api/admin/feeds/" + itoa(ref.ID) + "/fetch"
	code, prob := bob.do("POST", path, nil, nil)
	expect(t, "bob", code, prob, 403, "not_admin")
	code, prob = p.browser().do("POST", path, nil, nil)
	expect(t, "nobody", code, prob, 401, "signed_out")
	if n := hits.Load(); n != 1 {
		t.Fatalf("fetched %d times before an admin asked, want 1", n)
	}

	// Still blocked: the check fails like any fetch, and says why.
	var f api.Feed
	code, prob = ada.do("POST", path, nil, &f)
	expect(t, "still blocked", code, prob, 200, "")
	if f.ID != ref.ID || f.Status != "error" || f.Error != "HTTP 403 Forbidden" || hits.Load() != 2 {
		t.Fatalf("still blocked: %+v after %d fetches", f, hits.Load())
	}
	if ff := failing(); len(ff) != 1 || ff[0].Failures != 2 {
		t.Fatalf("after a failed check: %+v", ff)
	}

	// Unblocked: it's read at once, though its backoff has 20 minutes to go.
	blocked.Store(false)
	f = api.Feed{}
	code, prob = ada.do("POST", path, nil, &f)
	expect(t, "unblocked", code, prob, 200, "")
	if f.Status != "ok" || f.Error != "" || f.Nick != "shy" || f.Twts != 1 || hits.Load() != 3 {
		t.Fatalf("unblocked: %+v after %d fetches", f, hits.Load())
	}
	if ff := failing(); len(ff) != 0 {
		t.Fatalf("failing after it recovered: %+v", ff)
	}
	clk.add(5 * time.Minute)
	p.sync()
	if n := hits.Load(); n != 4 {
		t.Errorf("fetched %d times an interval later, want 4", n)
	}

	// The pod's own feeds aren't fetched; unknown ones aren't there.
	code, prob = ada.do("POST", "/api/admin/feeds/"+itoa(ada.ownFeed().ID)+"/fetch", nil, nil)
	expect(t, "own feed", code, prob, 422, "local_feed")
	code, prob = ada.do("POST", "/api/admin/feeds/999999/fetch", nil, nil)
	expect(t, "unknown feed", code, prob, 404, "not_found")
}
