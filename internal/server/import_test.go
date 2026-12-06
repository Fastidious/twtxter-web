package server

import (
	"context"
	"io"
	"net/http"
	"testing"
	"time"

	"git.mills.io/fastidious/twtxter/twtxt"

	"git.mills.io/fastidious/twtxter-web/internal/api"
	"git.mills.io/fastidious/twtxter-web/internal/events"
)

func fetchFeed(t *testing.T, u string) *twtxt.Feed {
	t.Helper()
	res, err := http.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return twtxt.ParseBytes(b)
}

func hashes(f *twtxt.Feed, url string) map[string]bool {
	out := map[string]bool{}
	for _, tw := range f.Twts {
		h, _ := twtxt.Hash(url, tw.Created, tw.Text)
		out[h] = true
	}
	return out
}

// An imported feed keeps its first "# url", so its twts and its archive
// keep their hashes; the pod's copy of the old feed becomes it.
func TestImport(t *testing.T) {
	p, fx, _, people := syncPod(t)
	bob, carol := people["bob"], people["carol"]
	ctx := context.Background()
	src := fx.feed("prologic")

	// bob followed the feed where it was, and bookmarked a twt of it.
	bob.follow(src)
	p.sync()
	var before api.Page[api.Twt]
	bob.do("GET", "/api/timeline", nil, &before)
	if len(before.Items) == 0 {
		t.Fatal("bob's timeline is empty")
	}
	marked := before.Items[0]
	if code, _ := bob.do("PUT", "/api/twts/"+marked.Hash+"/bookmark", nil, nil); code != 204 {
		t.Fatalf("bookmark: %d", code)
	}

	carolUser, _ := p.st.UserByNick(ctx, "carol")
	ch, stop := p.s.hub.Subscribe(carolUser.ID)
	defer stop()
	var started api.ImportProgress
	if code, prob := carol.do("POST", "/api/me/import", api.ImportRequest{URL: src}, &started); code != 202 {
		t.Fatalf("import: %d %v", code, prob)
	}
	e, ok := waitFor(ch, 10*time.Second, func(e events.Event) bool {
		if e.Name != api.EventImport {
			return false
		}
		st := e.Data.(api.ImportProgress).Stage
		return st == "done" || st == "failed"
	})
	p.s.imports.Wait()
	if !ok {
		t.Fatal("the import never finished")
	}
	prog := e.Data.(api.ImportProgress)
	if prog.Stage != "done" || prog.Archives != 1 || prog.Error != "" {
		t.Fatalf("import: %+v", prog)
	}

	// The served feed: the old identity first, the pod's address after it,
	// carol's nick, and the same hashes as the original.
	orig := fetchFeed(t, src)
	got, body := p.served("carol")
	urls := got.Meta.URLs()
	if len(urls) < 2 || urls[0] != src || urls[1] != "http://pod.test/~carol/twtxt.txt" || got.Meta.Nick() != "carol" {
		t.Fatalf("imported feed header:\n%s", body)
	}
	// Its follows came along, counted as the original counted them.
	if n, ok := got.Meta.Following(); !ok || n != 4 || len(got.Meta.Follows()) != 4 {
		t.Errorf("imported feed: following %d (%v), %d follows, want 4 and 4:\n%s", n, ok, len(got.Meta.Follows()), body)
	}
	want, have := hashes(orig, src), hashes(got, urls[0])
	if len(want) == 0 || len(want) != len(have) {
		t.Fatalf("%d twts imported, want %d", len(have), len(want))
	}
	for h := range want {
		if !have[h] {
			t.Errorf("twt %s lost its hash", h)
		}
	}
	// The archive, served beside it, hashes the same too.
	origArch := fetchFeed(t, twtxt.ResolveURL(src, "twtxt-archive-1.txt"))
	code, _, ab := p.get("/~carol/twtxt-archive-1.txt")
	if code != 200 {
		t.Fatalf("archive: %d", code)
	}
	gotArch := twtxt.ParseBytes([]byte(ab))
	wantA, haveA := hashes(origArch, src), hashes(gotArch, urls[0])
	if len(wantA) != 5 || len(haveA) != 5 {
		t.Fatalf("archive twts: %d, want 5", len(haveA))
	}
	for h := range wantA {
		if !haveA[h] {
			t.Errorf("archived twt %s lost its hash", h)
		}
	}
	// The pod knows the archived twts as carol's.
	var tw api.Twt
	for h := range wantA {
		if code, _ := carol.do("GET", "/api/twts/"+h, nil, &tw); code != 200 || tw.Feed.Nick != "carol" || !tw.State.Archived {
			t.Errorf("archived twt %s: %d %+v", h, code, tw.Feed)
		}
		break
	}

	// bob's follow follows carol's feed now, and his bookmark stayed.
	var following []api.FollowItem
	bob.do("GET", "/api/following", nil, &following)
	found := false
	for _, f := range following {
		found = found || f.Feed.URL == "http://pod.test/~carol/twtxt.txt"
		if f.Feed.URL == src {
			t.Error("bob still follows the old copy")
		}
	}
	if !found {
		t.Errorf("bob doesn't follow carol's feed: %+v", following)
	}
	var bm api.Page[api.Twt]
	bob.do("GET", "/api/bookmarks", nil, &bm)
	if len(bm.Items) != 1 || bm.Items[0].Hash != marked.Hash || bm.Items[0].Feed.Nick != "carol" {
		t.Errorf("bob's bookmarks: %+v", bm.Items)
	}
	// Nothing imported is news to anyone.
	var counts api.Counts
	bob.do("GET", "/api/counts", nil, &counts)
	if counts.Pod != 0 {
		t.Errorf("bob has %d unread in the Pod tab after an import", counts.Pod)
	}

	// Only into an empty feed.
	if code, prob := carol.do("POST", "/api/me/import", api.ImportRequest{URL: src}, nil); code != 409 || prob.Code != "feed_not_empty" {
		t.Errorf("second import: %d %v", code, prob)
	}
	// Posting goes on from the imported feed.
	carol.post(api.PostRequest{Text: "Moved in"})
	got, _ = p.served("carol")
	if len(got.Twts) != len(orig.Twts)+1 {
		t.Errorf("after posting carol's feed has %d twts", len(got.Twts))
	}
}
