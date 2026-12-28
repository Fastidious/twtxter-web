package server

import (
	"context"
	"fmt"
	"math/rand/v2"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"git.mills.io/fastidious/twtxter/twtxt"

	"git.mills.io/fastidious/twtxter-web/internal/api"
	"git.mills.io/fastidious/twtxter-web/internal/store"
)

// Every list, through the API, on a pod following 500 feeds with 50,000
// twts between them, a third of them replies: under 50 ms at p95.
func TestTimelinePerf(t *testing.T) {
	if testing.Short() || raceEnabled {
		t.Skip("builds 50,000 twts, and times them")
	}
	const feeds, perFeed = 500, 100
	p := newPod(t, t.TempDir())
	ada := p.browser()
	if code, prob := ada.do("POST", "/api/setup", api.SetupRequest{Token: p.setupToken(), Nick: "ada", Password: "adas password"}, nil); code != 200 {
		t.Fatalf("setup: %d %v", code, prob)
	}
	ctx := context.Background()
	u, _ := p.st.UserByNick(ctx, "ada")
	rng := rand.New(rand.NewPCG(1, 2))
	now := time.Now().Truncate(time.Second)
	var hashes []string
	start := time.Now()
	for i := range feeds {
		fu := fmt.Sprintf("https://f%d.example/twtxt.txt", i)
		f, err := p.st.EnsureFeed(ctx, fu, twtxt.NormalizeFeedURL(fu), now)
		if err != nil {
			t.Fatal(err)
		}
		var twts []store.NewTwt
		for j := range perFeed {
			at := now.Add(-time.Duration(rng.IntN(60*24*3600)) * time.Second)
			text := fmt.Sprintf("Twt %d of feed %d, with a [link](https://example.com/%d) and some **words**", j, i, j)
			if len(hashes) > 0 && rng.IntN(3) == 0 { // a third are replies
				text = "(#" + hashes[rng.IntN(len(hashes))] + ") " + text
			}
			if rng.IntN(20) == 0 {
				text += " @<ada http://pod.test/~ada/twtxt.txt>"
			}
			if j%10 == 0 {
				text += " #perf"
			}
			hash, ver := twtxt.Hash(fu, at, text)
			nt := store.NewTwt{Hash: hash, Version: ver, Created: at, TsRaw: twtxt.FormatTimestamp(at), Text: text}
			if s := twtxt.SubjectOf(text); s != nil {
				nt.Parent = s.Hash
			}
			twts = append(twts, nt)
			hashes = append(hashes, hash)
		}
		if _, err := p.st.ApplyFeed(ctx, f.ID, store.FeedMeta{HashURL: fu, Nick: fmt.Sprintf("n%d", i%300)}, twts,
			store.Fetched{At: now, Next: now.Add(time.Hour)}); err != nil {
			t.Fatal(err)
		}
		if err := p.st.Subscribe(ctx, u.ID, f.ID, "", now); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("built %d twts in %s", feeds*perFeed, time.Since(start).Round(time.Millisecond))

	measure := func(b *browser, name, path string, runs int) time.Duration {
		t.Helper()
		var times []time.Duration
		for range runs {
			t0 := time.Now()
			if code, prob := b.do("GET", path, nil, nil); code != 200 {
				t.Fatalf("%s: %d %v", path, code, prob)
			}
			times = append(times, time.Since(t0))
		}
		slices.Sort(times)
		p95 := times[len(times)*95/100]
		t.Logf("%-22s p50 %6s  p95 %6s", name, times[len(times)/2].Round(10*time.Microsecond), p95.Round(10*time.Microsecond))
		return p95
	}
	// Paging through the grouped timeline meets each conversation once,
	// in order of its latest twt.
	{
		var walked []store.Conversation
		var c store.Cursor
		for {
			page, next, err := p.st.Conversations(ctx, store.List{UserID: u.ID, Before: c, Limit: 50})
			if err != nil {
				t.Fatal(err)
			}
			walked = append(walked, page...)
			if next == "" {
				break
			}
			c, _ = store.ParseCursor(next)
		}
		want := map[string]int64{}
		for c := (store.Cursor{}); ; {
			ts, next, err := p.st.Twts(ctx, store.List{UserID: u.ID, View: "timeline", Before: c, Limit: 5000})
			if err != nil {
				t.Fatal(err)
			}
			for _, tw := range ts {
				want[tw.Root] = max(want[tw.Root], tw.Created)
			}
			if next == "" {
				break
			}
			c, _ = store.ParseCursor(next)
		}
		seen := map[string]bool{}
		for i, cv := range walked {
			if seen[cv.Root] {
				t.Fatalf("conversation %s twice", cv.Root)
			}
			seen[cv.Root] = true
			if want[cv.Root] != cv.ActiveAt {
				t.Fatalf("conversation %s active at %d, want %d", cv.Root, cv.ActiveAt, want[cv.Root])
			}
			if i > 0 && cv.ActiveAt > walked[i-1].ActiveAt {
				t.Fatalf("conversations out of order at %d", i)
			}
		}
		if len(walked) != len(want) {
			t.Fatalf("walked %d conversations, want %d", len(walked), len(want))
		}
		t.Logf("%d conversations, paged in order", len(walked))
	}
	var first api.Page[api.Twt]
	ada.do("GET", "/api/timeline", nil, &first)
	page := "/api/timeline?before=" + url.QueryEscape(first.Next)

	for _, m := range []struct{ name, path string }{
		{"timeline, first page", "/api/timeline"},
		{"timeline, next page", page},
		{"grouped timeline", "/api/conversations"},
		{"unread", "/api/unread"},
		{"mentions", "/api/mentions"},
		{"counts", "/api/counts"},
		{"thread", "/api/threads/" + first.Items[0].Root},
		{"search, common word", "/api/search?q=words"},
		{"search, rare phrase", "/api/search?q=" + url.QueryEscape(`"of feed 217"`)},
		{"search, a tag", "/api/search?q=" + url.QueryEscape("#perf")},
		{"search, a week", "/api/search?q=" + url.QueryEscape("since "+now.AddDate(0, 0, -7).Format("2 Jan 2006"))},
		{"search, word and day", "/api/search?q=" + url.QueryEscape("words "+now.AddDate(0, 0, -3).Format("2006-01-02"))},
	} {
		if p95 := measure(ada, m.name, m.path, 100); p95 > 50*time.Millisecond {
			t.Errorf("%s: p95 %s, want under 50ms", m.name, p95)
		}
	}

	// A connected app: its first copy, then asking with nothing new, both
	// for someone who follows it all and for someone who follows nothing,
	// whose sync looks through everyone else's twts.
	var inv api.Invite
	ada.do("POST", "/api/me/invites", nil, &inv)
	bob := p.browser()
	if code, prob := bob.do("POST", "/api/join", api.JoinRequest{Code: inv.URL[strings.LastIndex(inv.URL, "/")+1:], Nick: "bob", Password: "bobs password"}, nil); code != 200 {
		t.Fatalf("join: %d %v", code, prob)
	}
	for _, who := range []struct {
		name string
		b    *browser
		want int
	}{{"ada", ada, feeds * perFeed}, {"bob", bob, 0}} {
		t0, n, pages, cursor, tag := time.Now(), 0, 0, "", ""
		for more := true; more; {
			var out api.Sync
			who.b.do("GET", "/api/sync?since="+cursor, nil, &out)
			n, pages, cursor, more = n+len(out.Twts), pages+1, out.Cursor, out.More
			if out.Account != nil {
				tag = out.Account.FeedsTag
			}
		}
		took := time.Since(t0)
		t.Logf("%s's first copy: %d twts in %d pages, %s", who.name, n, pages, took.Round(time.Millisecond))
		if n != who.want || took > 10*time.Second {
			t.Errorf("%s's first copy: %d twts in %s, want %d within 10s", who.name, n, took, who.want)
		}
		if p95 := measure(who.b, who.name+", nothing new", "/api/sync?since="+cursor+"&feeds="+tag, 50); p95 > 50*time.Millisecond {
			t.Errorf("%s's sync with nothing new: p95 %s, want under 50ms", who.name, p95)
		}
	}
}
