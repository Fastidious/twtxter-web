package server

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"git.mills.io/fastidious/twtxter/fetch"
	"git.mills.io/fastidious/twtxter/fetch/fetchtest"
	"git.mills.io/fastidious/twtxter/fixtures"
	"git.mills.io/fastidious/twtxter/twtxt"

	"git.mills.io/fastidious/twtxter-web/internal/api"
	"git.mills.io/fastidious/twtxter-web/internal/config"
	"git.mills.io/fastidious/twtxter-web/internal/events"
	"git.mills.io/fastidious/twtxter-web/internal/store"
)

// all reads every page of a list.
func (b *browser) all(path string) (items []api.Twt, first api.Page[api.Twt]) {
	b.p.t.Helper()
	next := ""
	for i := 0; i < 100; i++ {
		var pg api.Page[api.Twt]
		p := path
		if next != "" {
			sep := "?"
			if strings.Contains(p, "?") {
				sep = "&"
			}
			p += sep + "before=" + url.QueryEscape(next)
		}
		if code, prob := b.do("GET", p, nil, &pg); code != 200 {
			b.p.t.Fatalf("GET %s: %d %v", p, code, prob)
		}
		if i == 0 {
			first = pg
		}
		items = append(items, pg.Items...)
		if next = pg.Next; next == "" {
			return items, first
		}
	}
	b.p.t.Fatalf("%s: too many pages", path)
	return nil, first
}

func (p *testPod) userID(nick string) int64 {
	p.t.Helper()
	u, err := p.st.UserByNick(context.Background(), nick)
	if err != nil {
		p.t.Fatal(err)
	}
	return u.ID
}

// tuiTwt is what twtxter's core.NewSince looks at.
type tuiTwt struct {
	Read      bool
	FirstSeen time.Time
}

// tuiNewSince is twtxter's core.NewSince (internal/core/index.go),
// verbatim but for the type: unread twts first seen after t.
func tuiNewSince(twts []*tuiTwt, t time.Time) int {
	n := 0
	for _, tw := range twts {
		if !tw.Read && tw.FirstSeen.After(t) {
			n++
		}
	}
	return n
}

// The divider counts what twtxter's NewSince counts on the same timeline,
// from the end of the last visit, and sits where twtxter puts it: under
// the oldest new twt in the list.
func TestDivider(t *testing.T) {
	p, fx, clk, people := syncPod(t)
	ada := people["ada"]
	for _, f := range fixtures.Follows {
		ada.follow(fx.feed(f[1]), f[0])
	}
	p.sync()
	adaID := p.userID("ada")
	ctx := context.Background()

	// A first visit has no "since you left".
	_, first := ada.all("/api/timeline")
	if first.Divider != nil {
		t.Fatalf("divider on the first visit: %+v", first.Divider)
	}

	// Ada's visit, through a real event stream: open, then closed.
	stream := func() func() {
		sctx, cancel := context.WithCancel(ctx)
		req, _ := http.NewRequestWithContext(sctx, "GET", p.srv.URL+"/api/events", nil)
		res, err := ada.c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		buf := make([]byte, 64)
		_, _ = res.Body.Read(buf) // the counts: the stream is open
		return func() {
			cancel()
			res.Body.Close()
		}
	}
	var ended int64
	sessionEnd := func() int64 {
		var v int64
		defer func() { ended = v }()
		for i := 0; i < 200; i++ {
			v, _ = p.st.SessionEnd(ctx, adaID)
			if v != 0 && v != ended {
				return v
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("the visit never ended")
		return 0
	}
	stream()()
	left := sessionEnd()

	// Away for an hour, while new twts arrive and the pod fetches them.
	clk.add(30 * time.Minute)
	for i, who := range []string{"movq", "lyse", "movq", "prologic", "bender"} {
		fx.fx.AddTwt(who, clk.now().Add(-time.Duration(10-i)*time.Minute), fmt.Sprintf("Twt %d while ada was away", i+1))
	}
	// One arrives back-dated: written before she left, seen after.
	fx.fx.AddTwt("xuu", time.UnixMilli(left).Add(-2*time.Hour), "Written before ada left, fetched after")
	p.sync()
	clk.add(30 * time.Minute)

	// She comes back: a new visit.
	closeStream := stream()
	defer func() { closeStream() }()
	items, page := ada.all("/api/timeline")
	// One she reads from her phone, say.
	for _, tw := range items {
		if strings.HasPrefix(tw.Snippet, "Twt 3 ") {
			ada.do("PUT", "/api/twts/"+tw.Hash+"/read", nil, nil)
		}
	}
	items, page = ada.all("/api/timeline")

	// twtxter's count and placement, on the same twts.
	since, err := p.st.VisitSince(ctx, adaID)
	if err != nil || since != left {
		t.Fatalf("visit since %d, want the last visit's end %d (%v)", since, left, err)
	}
	seen := map[string]int64{}
	for _, tw := range items {
		st, err := p.st.TwtByHash(ctx, tw.Hash)
		if err != nil {
			t.Fatal(err)
		}
		seen[tw.Hash] = st.FirstSeen
	}
	tl := make([]*tuiTwt, len(items))
	last := -1
	for i, tw := range items {
		tl[i] = &tuiTwt{Read: tw.State.Read, FirstSeen: time.UnixMilli(seen[tw.Hash])}
		if !tl[i].Read && tl[i].FirstSeen.After(time.UnixMilli(since)) {
			last = i
		}
	}
	want := tuiNewSince(tl, time.UnixMilli(since))
	if want != 5 {
		t.Fatalf("twtxter counts %d new, want 5 (6 arrived, 1 read)", want)
	}
	if page.Divider == nil || page.Divider.Count != want {
		t.Fatalf("divider %+v, twtxter's NewSince %d", page.Divider, want)
	}
	if page.Divider.AfterHash != items[last+1].Hash {
		t.Errorf("divider above %s, twtxter puts it above %s (after item %d)", page.Divider.AfterHash, items[last+1].Hash, last)
	}

	// A reload, the stream dropped and reopened at once, is the same visit.
	closeStream()
	sessionEnd()
	clk.add(30 * time.Second)
	closeStream = stream()
	_, again := ada.all("/api/timeline")
	if again.Divider == nil || !reflect.DeepEqual(*again.Divider, *page.Divider) {
		t.Errorf("after a reload: %+v, want %+v", again.Divider, page.Divider)
	}
	// Only the timeline has one, as in twtxter.
	var mentions api.Page[api.Twt]
	ada.do("GET", "/api/mentions", nil, &mentions)
	if mentions.Divider != nil {
		t.Errorf("mentions divider: %+v", mentions.Divider)
	}

	// The divider names the twts it counts, in the list's order, for the
	// list to count down as she reads them.
	var fresh []string
	for i, tw := range items {
		if !tl[i].Read && tl[i].FirstSeen.After(time.UnixMilli(since)) {
			fresh = append(fresh, tw.Hash)
		}
	}
	if !slices.Equal(page.Divider.Hashes, fresh) {
		t.Errorf("divider names %v, want the new twts %v", page.Divider.Hashes, fresh)
	}

	// What her filters hide isn't counted: she couldn't read it down.
	var f api.Filter
	ada.do("POST", "/api/me/filters", api.FilterRequest{Kind: "keyword", Value: "Twt 5 while", Action: "hide"}, &f)
	_, filtered := ada.all("/api/timeline")
	if filtered.Divider == nil || filtered.Divider.Count != want-1 || len(filtered.Divider.Hashes) != want-1 {
		t.Errorf("with a filter hiding one: %+v, want %d", filtered.Divider, want-1)
	}

	// Once she's read them all, it's gone.
	for _, h := range filtered.Divider.Hashes {
		ada.do("PUT", "/api/twts/"+h+"/read", nil, nil)
	}
	if _, done := ada.all("/api/timeline"); done.Divider != nil {
		t.Errorf("all read, the divider stays: %+v", done.Divider)
	}
}

// Filters dim or hide the twts of others that match, as twtxter's do:
// keywords in any case, regular expressions as written.
func TestFilters(t *testing.T) {
	p, fx, clk, people := syncPod(t)
	ada, bob := people["ada"], people["bob"]
	for _, f := range fixtures.Follows {
		ada.follow(fx.feed(f[1]), f[0])
	}
	p.sync()
	items, _ := ada.all("/api/timeline")
	find := func(items []api.Twt, sub string) *api.Twt {
		for i := range items {
			if strings.Contains(items[i].Raw, sub) {
				return &items[i]
			}
		}
		return nil
	}
	sunset := find(items, "sunset I shot")
	if sunset == nil || find(items, "Twt Hash v2") == nil {
		t.Fatal("fixture twts missing")
	}

	add := func(b *browser, kind, value, action string) (api.Filter, int, api.Problem) {
		var f api.Filter
		code, prob := b.do("POST", "/api/me/filters", api.FilterRequest{Kind: kind, Value: value, Action: action}, &f)
		return f, code, prob
	}
	_, code, prob := add(ada, "regex", "(unclosed", "hide")
	expect(t, "a bad pattern", code, prob, 422, "bad_filter")
	if !strings.Contains(prob.Fields["value"], "regular expression") {
		t.Errorf("bad pattern message: %q", prob.Fields["value"])
	}
	_, code, prob = add(ada, "keyword", "  ", "hide")
	expect(t, "an empty keyword", code, prob, 422, "bad_filter")

	// A regex that dims: case-sensitive as written.
	dim, code, prob := add(ada, "regex", `\bHash v[0-9]\b`, "dim")
	expect(t, "a dim filter", code, prob, 201, "")
	_, code, prob = add(ada, "regex", `\bHash v[0-9]\b`, "dim")
	expect(t, "the same filter again", code, prob, 409, "filter_exists")
	items, _ = ada.all("/api/timeline")
	if tw := find(items, "Twt Hash v2"); tw == nil || !tw.State.Dim {
		t.Errorf("the regex should dim the v2 twt: %+v", tw)
	}
	if tw := find(items, "sunset I shot"); tw == nil || tw.State.Dim {
		t.Error("the regex dims what it doesn't match")
	}

	// A keyword that hides, in any case: gone from lists, threads and
	// search, and read, so it leaves no count.
	ada.do("PUT", "/api/twts/"+sunset.Hash+"/read", nil, nil)
	ada.do("DELETE", "/api/twts/"+sunset.Hash+"/read", nil, nil) // unread again
	var before api.Counts
	ada.do("GET", "/api/counts", nil, &before)
	hide, code, prob := add(ada, "keyword", "SUNSET", "hide")
	expect(t, "a hide filter", code, prob, 201, "")
	items, _ = ada.all("/api/timeline")
	if find(items, "sunset I shot") != nil {
		t.Error("the keyword should hide the sunset twt")
	}
	var after api.Counts
	ada.do("GET", "/api/counts", nil, &after)
	if after.Timeline != before.Timeline-1 {
		t.Errorf("unread %d → %d: what a filter hides is read", before.Timeline, after.Timeline)
	}
	var found api.Page[api.Twt]
	ada.do("GET", "/api/search?q=sunset", nil, &found)
	if len(found.Items) != 0 {
		t.Errorf("search shows a hidden twt: %d", len(found.Items))
	}
	// Bob has no filters.
	bob.follow(fx.feed("lyse"))
	p.sync()
	bobs, _ := bob.all("/api/feeds/" + itoa(sunset.Feed.ID) + "/twts")
	if tw := find(bobs, "sunset I shot"); tw == nil || tw.State.Dim {
		t.Error("ada's filters reach bob")
	}

	// A new twt the filter hides brings ada no news and no count.
	clk.add(10 * time.Minute)
	fx.fx.AddTwt("lyse", clk.now().Add(-time.Minute), "Another sunset, sorry")
	ada.do("GET", "/api/counts", nil, &before)
	p.sync()
	ada.do("GET", "/api/counts", nil, &after)
	if after.Timeline != before.Timeline {
		t.Errorf("a hidden twt counted: %d → %d", before.Timeline, after.Timeline)
	}

	// Filters go as they came.
	var list struct{ Items []api.Filter }
	ada.do("GET", "/api/me/filters", nil, &list)
	if len(list.Items) != 2 || list.Items[0].ID != dim.ID || list.Items[1].ID != hide.ID {
		t.Fatalf("filters: %+v", list.Items)
	}
	code, prob = bob.do("DELETE", "/api/me/filters/"+itoa(hide.ID), nil, nil)
	expect(t, "someone else's filter", code, prob, 404, "not_found")
	ada.do("DELETE", "/api/me/filters/"+itoa(hide.ID), nil, nil)
	items, _ = ada.all("/api/timeline")
	if find(items, "sunset I shot") == nil {
		t.Error("the twt should be back without the filter")
	}
}

// Search finds words wherever they are in a twt: across its lines, inside
// Markdown, in any case and accent.
func TestSearch(t *testing.T) {
	p, fx, _, people := syncPod(t)
	ada := people["ada"]
	for _, f := range fixtures.Follows {
		ada.follow(fx.feed(f[1]), f[0])
	}
	p.sync()
	for _, c := range []struct{ q, want string }{
		{"line two three", "A multiline twt"},     // across U+2028 line breaks
		{`"two line three"`, "A multiline twt"},   // as a phrase, too
		{"bold italic strike", "Some _markdown_"}, // inside **, * and ~~
		{"println hello", "Some _markdown_"},      // in a code block
		{`"twt hash v2" epoch`, "Anyone tried"},   // a phrase inside **bold**
		{"WISE quoting", "Some _markdown_"},       // in a quote, any case
		{"photograph", "sunset I shot"},           // a word's start: #photography
		{"from:movq multiline", "A multiline twt"},
	} {
		var pg api.Page[api.Twt]
		if code, prob := ada.do("GET", "/api/search?q="+url.QueryEscape(c.q), nil, &pg); code != 200 {
			t.Fatalf("search %q: %d %v", c.q, code, prob)
		}
		if len(pg.Items) != 1 || !strings.Contains(pg.Items[0].Raw, c.want) {
			var got []string
			for _, tw := range pg.Items {
				got = append(got, tw.Snippet)
			}
			t.Errorf("search %q: %q, want the twt starting %q", c.q, got, c.want)
		}
	}
	for _, q := range []string{"**", `"`, "from:lyse multiline", "nothingmatchesthis"} {
		var pg api.Page[api.Twt]
		if code, prob := ada.do("GET", "/api/search?q="+url.QueryEscape(q), nil, &pg); code != 200 || len(pg.Items) != 0 {
			t.Errorf("search %q: %d %v, %d twts", q, code, prob, len(pg.Items))
		}
	}
}

// A #tag finds the twts that carry it, in any case, not those that only
// say the word. Dates are days in the reader's time zone, read in their
// locale's order, and the first page counts what the search finds, as
// the reader's filters leave it.
func TestSearchTagsAndDates(t *testing.T) {
	p, fx, clk, people := syncPod(t)
	ada := people["ada"]
	for _, f := range fixtures.Follows {
		ada.follow(fx.feed(f[1]), f[0])
	}
	clk.add(10 * time.Minute)
	fx.fx.AddTwt("lyse", time.Date(2025, 12, 7, 23, 30, 0, 0, time.UTC), "Late on the seventh, about #Twtxt")
	fx.fx.AddTwt("lyse", time.Date(2025, 12, 8, 1, 0, 0, 0, time.UTC), "Early on the eighth")
	p.sync()
	search := func(q string, params ...string) api.Search {
		t.Helper()
		var out api.Search
		path := "/api/search?q=" + url.QueryEscape(q)
		for _, kv := range params {
			path += "&" + kv
		}
		if code, prob := ada.do("GET", path, nil, &out); code != 200 {
			t.Fatalf("search %q: %d %v", q, code, prob)
		}
		return out
	}
	texts := func(s api.Search) []string {
		var out []string
		for _, tw := range s.Items {
			out = append(out, tw.Raw)
		}
		return out
	}

	tagged := search("#twtxt")
	if len(tagged.Items) != 3 || tagged.Total == nil || *tagged.Total != 3 {
		t.Fatalf("#twtxt: %q, total %v; want the 3 twts tagged so", texts(tagged), tagged.Total)
	}
	for _, tw := range tagged.Items {
		if !strings.Contains(strings.ToLower(tw.Raw), "#twtxt") {
			t.Errorf("#twtxt found %q", tw.Raw)
		}
	}
	if n := len(search("#TwTxT").Items); n != 3 {
		t.Errorf("#TwTxT: %d twts, want 3", n)
	}
	if words := search("twtxt"); len(words.Items) <= 3 {
		t.Errorf("the word twtxt: %q, want the tagged and the others too", texts(words))
	}
	if s := search("#twtxt from:lyse"); len(s.Items) != 1 || s.Match != "#twtxt from:lyse" || s.Dates != "" {
		t.Errorf("#twtxt from:lyse: %q, match %q, dates %q", texts(s), s.Match, s.Dates)
	}

	for _, c := range []struct {
		q      string
		params []string
		want   []string
		dates  string
	}{
		{"7 Dec 2025", []string{"order=dmy"}, []string{"Late on the seventh"}, "on 7 December 2025"},
		{"7 Dec 2025", []string{"tz=America/New_York"}, []string{"Early on the eighth", "Late on the seventh"}, "on December 7, 2025"},
		{"12-07-2025", nil, []string{"Late on the seventh"}, "on December 7, 2025"},
		{"12-07-2025", []string{"order=dmy"}, nil, "on 12 July 2025"},
		{"7 Dec 2025", []string{"tz=Nowhere/Atlantis"}, []string{"Late on the seventh"}, "on December 7, 2025"},
		{"#twtxt before 2026", nil, []string{"Late on the seventh"}, "before 2026"},
		{"before 2025", nil, nil, "before 2025"},
		{"since 2026 before 2025", nil, nil, "since 2026 and before 2025"},
	} {
		s := search(c.q, c.params...)
		got := texts(s)
		ok := len(got) == len(c.want) && s.Total != nil && *s.Total == len(got) && s.Dates == c.dates
		for i := 0; ok && i < len(got); i++ {
			ok = strings.HasPrefix(got[i], c.want[i])
		}
		if !ok {
			t.Errorf("%q %v: %q (total %v), dates %q; want %q, %q", c.q, c.params, got, s.Total, s.Dates, c.want, c.dates)
		}
	}

	// The count is what the reader sees.
	var f api.Filter
	if code, prob := ada.do("POST", "/api/me/filters", api.FilterRequest{Kind: "keyword", Value: "meetup", Action: "hide"}, &f); code != 201 {
		t.Fatalf("filter: %d %v", code, prob)
	}
	if s := search("#twtxt"); len(s.Items) != 2 || s.Total == nil || *s.Total != 2 {
		t.Errorf("#twtxt with the meetup hidden: %q, total %v; want 2", texts(s), s.Total)
	}
	if s := search("   "); len(s.Items) != 0 || s.Total != nil {
		t.Errorf("an empty search: %+v", s)
	}
}

// archiveHost serves a feed whose archives chain over three files, as
// lyse's does: dated names, each "# prev" relative to the file before.
func archiveHost(t *testing.T) (feedURL string, files map[string]string, twts map[string]string) {
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	feedURL = srv.URL + "/lyse/twtxt.txt"
	base := time.Now().UTC().Truncate(time.Second)
	twts = map[string]string{} // text: hash
	line := func(at time.Time, text string) string {
		h, _ := twtxt.Hash(feedURL, at, text)
		twts[text] = h
		return twtxt.FormatTwtLine(at, text)
	}
	head := "# nick = lyse\n# url = " + feedURL + "\n"
	oldest := base.AddDate(-2, 0, 0)
	older := base.AddDate(-1, 0, 0)
	files = map[string]string{
		"/lyse/twtxt-2024-05-01.txt": head + line(oldest, "The oldest twt, in the first archive") + "\n",
		"/lyse/twtxt-2025-05-01.txt": head + "# prev = x twtxt-2024-05-01.txt\n" +
			line(older, "A year ago, in the second archive") + "\n",
	}
	files["/lyse/twtxt.txt"] = head + "# prev = y twtxt-2025-05-01.txt\n" +
		line(base.Add(-time.Hour), "(#"+twts["A year ago, in the second archive"]+") Answering my own twt from a year ago") + "\n" +
		line(base.Add(-time.Minute), "Fresh, in the main feed") + "\n"
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		body, ok := files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = fmt.Fprint(w, body)
	})
	return feedURL, files, twts
}

// A feed's archives load on demand, a file at a time, as the Archive list
// reaches the end of what the pod has: their twts keep the hashes the main
// feed's identity gives them, and conversations reach back into them. The
// Archive lists only them, not the feed's current twts.
func TestArchives(t *testing.T) {
	p, fx, _, people := syncPod(t)
	ada := people["ada"]
	feedURL, _, twts := archiveHost(t)
	ref := ada.follow(feedURL)
	ada.follow(fx.feed("prologic"))
	p.sync()

	var f api.Feed
	ada.do("GET", "/api/feeds/"+itoa(ref.ID), nil, &f)
	if !f.HasArchive || f.Twts != 2 {
		t.Fatalf("feed: archive %v, %d twts", f.HasArchive, f.Twts)
	}
	main, _ := ada.all("/api/feeds/" + itoa(ref.ID) + "/twts")
	if len(main) != 2 {
		t.Fatalf("main feed: %d twts", len(main))
	}
	// The reply's parent isn't loaded yet: a thread with a missing start.
	var th api.Thread
	ada.do("GET", "/api/threads/"+twts["Fresh, in the main feed"], nil, &th)

	all, _ := ada.all("/api/feeds/" + itoa(ref.ID) + "/twts?archive=1")
	if got := raws(all); len(got) != 2 || got[0] != "A year ago, in the second archive" || got[1] != "The oldest twt, in the first archive" {
		t.Fatalf("the archive: %q", got)
	}
	for _, tw := range all {
		if want := twts[tw.Raw]; want != tw.Hash {
			t.Errorf("%q: hash %s, want %s (the main feed's identity)", tw.Raw, tw.Hash, want)
		}
		if !tw.State.Archived || !tw.State.Read {
			t.Errorf("%q: archived %v read %v", tw.Raw, tw.State.Archived, tw.State.Read)
		}
	}
	if main, _ = ada.all("/api/feeds/" + itoa(ref.ID) + "/twts"); len(main) != 2 {
		t.Errorf("the main feed with its archives loaded: %q", raws(main))
	}
	next, _ := p.st.ArchiveNext(context.Background(), ref.ID)
	if next != "-" {
		t.Errorf("archive_next %q after the chain's end", next)
	}
	// The year-old conversation is whole now.
	ada.do("GET", "/api/threads/"+twts["A year ago, in the second archive"], nil, &th)
	if th.Root != twts["A year ago, in the second archive"] || th.Size != 2 || th.Nodes[0].Twt == nil {
		t.Errorf("thread back into the archive: root %s, size %d", th.Root, th.Size)
	}
	// Archived twts stay out of the timeline, and bring no news.
	tl, _ := ada.all("/api/timeline")
	for _, tw := range tl {
		if tw.State.Archived {
			t.Errorf("archived twt in the timeline: %q", tw.Raw)
		}
	}
	// prologic's fixture archive loads the same way.
	var proFeed api.FeedRef
	for _, tw := range tl {
		if tw.Feed.Nick == "prologic" {
			proFeed = tw.Feed
		}
	}
	pro, _ := ada.all("/api/feeds/" + itoa(proFeed.ID) + "/twts?archive=1")
	n := 0
	for _, tw := range pro {
		if strings.HasPrefix(tw.Raw, "Archived twt") {
			n++
		}
	}
	if n != 5 || len(pro) != 5 {
		t.Errorf("prologic's archive: %d of 5 archived twts, %d in all", n, len(pro))
	}
}

func raws(ts []api.Twt) []string {
	out := make([]string, len(ts))
	for i, tw := range ts {
		out[i] = tw.Raw
	}
	return out
}

// changingHost serves feed files a test may change between fetches.
type changingHost struct {
	url   string // the feed: /twtxt.txt
	mu    sync.Mutex
	files map[string]string
}

func newChangingHost(t *testing.T) *changingHost {
	h := &changingHost{files: map[string]string{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.mu.Lock()
		body, ok := h.files[r.URL.Path]
		h.mu.Unlock()
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = fmt.Fprint(w, body)
	}))
	t.Cleanup(srv.Close)
	h.url = srv.URL + "/twtxt.txt"
	return h
}

// set replaces the files served, by path; a "# url" line heads each.
func (h *changingHost) set(files map[string]string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.files = map[string]string{}
	for path, body := range files {
		h.files[path] = "# nick = rota\n# url = " + h.url + "\n" + body
	}
}

// A long archive chain reads to its end, however many files it takes,
// even when a run of them adds nothing the pod doesn't have: a page that
// has fetched its share of files while more remain asks to go on.
func TestArchiveChainReadsToItsEnd(t *testing.T) {
	for _, c := range []struct {
		name  string
		dups  int // files at the chain's start that repeat a twt of the main feed
		files int // files after them, a twt each
	}{
		{"a twt per file", 0, 12},
		{"a run that adds nothing", 7, 2},
	} {
		t.Run(c.name, func(t *testing.T) {
			p, _, _, people := syncPod(t)
			ada := people["ada"]
			h := newChangingHost(t)
			base := time.Now().UTC().Truncate(time.Second)
			current := twtxt.FormatTwtLine(base.Add(-time.Minute), "In the main feed") + "\n"
			files := map[string]string{"/twtxt.txt": "# prev = a archive-1.txt\n" + current}
			total := c.dups + c.files
			var want []string
			for i := 1; i <= total; i++ {
				body := current
				if i > c.dups {
					text := fmt.Sprintf("Archived, in file %d", i)
					want = append(want, text)
					body = twtxt.FormatTwtLine(base.Add(-time.Duration(i)*time.Hour), text) + "\n"
				}
				if i < total {
					body = fmt.Sprintf("# prev = a archive-%d.txt\n", i+1) + body
				}
				files[fmt.Sprintf("/archive-%d.txt", i)] = body
			}
			h.set(files)
			ref := ada.follow(h.url)
			p.sync()

			path := "/api/feeds/" + itoa(ref.ID) + "/twts?archive=1"
			all, first := ada.all(path)
			if got := raws(all); strings.Join(got, "|") != strings.Join(want, "|") {
				t.Errorf("the archive: %q, want %q", got, want)
			}
			if first.Next == "" {
				t.Errorf("the first page (%d twts) ends the list with files still to read", len(first.Items))
			}
			if next, _ := p.st.ArchiveNext(context.Background(), ref.ID); next != "-" {
				t.Errorf("archive_next %q after the chain's end", next)
			}
		})
	}
}

// A feed that rotates moves twts the pod has seen into an archive: they
// leave the main feed and turn up in the Archive, the new file read even
// when the pod had already read the chain to its end. A twt put back in
// the feed afterwards leaves the Archive again.
func TestArchiveAfterRotation(t *testing.T) {
	p, _, clk, people := syncPod(t)
	ada := people["ada"]
	h := newChangingHost(t)
	base := time.Now().UTC().Truncate(time.Second)
	line := func(ago time.Duration, text string) string { return twtxt.FormatTwtLine(base.Add(-ago), text) + "\n" }
	a, b, c := line(3*time.Hour, "Twt A"), line(2*time.Hour, "Twt B"), line(time.Hour, "Twt C")
	old := line(48*time.Hour, "In the old archive")
	h.set(map[string]string{"/twtxt.txt": "# prev = o old.txt\n" + a + b, "/old.txt": old})
	ref := ada.follow(h.url)
	p.sync()
	feedTwts := "/api/feeds/" + itoa(ref.ID) + "/twts"
	if got, _ := ada.all(feedTwts + "?archive=1"); strings.Join(raws(got), "|") != "In the old archive" {
		t.Fatalf("the archive before rotating: %q", raws(got))
	}

	h.set(map[string]string{"/twtxt.txt": "# prev = n new.txt\n" + c, "/new.txt": "# prev = o old.txt\n" + a + b, "/old.txt": old})
	clk.add(10 * time.Minute)
	p.sync()
	if got, _ := ada.all(feedTwts); strings.Join(raws(got), "|") != "Twt C" {
		t.Errorf("the feed after rotating: %q", raws(got))
	}
	if got, _ := ada.all(feedTwts + "?archive=1"); strings.Join(raws(got), "|") != "Twt B|Twt A|In the old archive" {
		t.Errorf("the archive after rotating: %q", raws(got))
	}

	h.set(map[string]string{"/twtxt.txt": "# prev = n new.txt\n" + a + c, "/new.txt": "# prev = o old.txt\n" + a + b, "/old.txt": old})
	clk.add(10 * time.Minute)
	p.sync()
	var f api.Feed
	ada.do("GET", "/api/feeds/"+itoa(ref.ID), nil, &f)
	if f.Status != "ok" {
		t.Errorf("the feed with a twt back from its archive: %s %s", f.Status, f.Error)
	}
	if got, _ := ada.all(feedTwts); strings.Join(raws(got), "|") != "Twt C|Twt A" {
		t.Errorf("the feed with a twt back from its archive: %q", raws(got))
	}
	if got, _ := ada.all(feedTwts + "?archive=1"); strings.Join(raws(got), "|") != "Twt B|In the old archive" {
		t.Errorf("the archive with a twt back in the feed: %q", raws(got))
	}
}

// A Gemini server whose certificate changes stops being read until an
// admin reviews the new one; once trusted, fetching resumes. Gopher feeds
// are read too.
func TestGeminiCertReview(t *testing.T) {
	p, _, clk, people := syncPod(t)
	ada, bob := people["ada"], people["bob"]
	now := time.Now().UTC().Truncate(time.Second)
	body := "# nick = gem\n" + twtxt.FormatTwtLine(now.Add(-time.Hour), "Hello from Gemini space") + "\n"
	gem := fetchtest.NewGemini(t, func(string) (int, string, string) { return 20, "text/plain", body })
	gemURL := gem.URL + "/twtxt.txt"
	ref := bob.follow(gemURL)
	gopher := fetchtest.NewGopher(t, func(string) string {
		return "# nick = goph\n" + twtxt.FormatTwtLine(now.Add(-time.Hour), "Hello from gopherspace") + "\n"
	})
	gref := bob.follow(gopher.URL + "/0/twtxt.txt")
	p.sync()
	for id, want := range map[int64]string{ref.ID: "Hello from Gemini space", gref.ID: "Hello from gopherspace"} {
		got, _ := bob.all("/api/feeds/" + itoa(id) + "/twts")
		if len(got) != 1 || got[0].Raw != want {
			t.Fatalf("feed %d: %+v", id, got)
		}
	}

	// A new key, long before the old certificate expires.
	gem.SetCert(t, now.AddDate(1, 0, 0))
	body += twtxt.FormatTwtLine(now.Add(-time.Minute), "Posted after the certificate changed") + "\n"
	clk.add(10 * time.Minute)
	p.sync()
	var f api.Feed
	bob.do("GET", "/api/feeds/"+itoa(ref.ID), nil, &f)
	if f.Status != "cert_changed" || f.Cert == nil || f.Cert.Server != fetch.PinKey(gemURL) ||
		f.Cert.Trusted == "" || f.Cert.Presented == "" || f.Cert.Trusted == f.Cert.Presented || f.Cert.TrustedAt == 0 {
		t.Fatalf("after the change: status %q, review %+v", f.Status, f.Cert)
	}
	if got, _ := bob.all("/api/feeds/" + itoa(ref.ID) + "/twts"); len(got) != 1 {
		t.Fatalf("read despite the changed certificate: %d twts", len(got))
	}
	var items []api.FollowItem
	bob.do("GET", "/api/following", nil, &items)
	for _, it := range items {
		if it.Feed.ID == ref.ID && it.Status != "cert_changed" {
			t.Errorf("following shows %q", it.Status)
		}
	}

	// The admins' list has it, with the feeds waiting on it, and their
	// counts say it waits.
	var waiting []api.CertReview
	ada.do("GET", "/api/admin/certs", nil, &waiting)
	if len(waiting) != 1 || waiting[0].Presented != f.Cert.Presented || len(waiting[0].Feeds) != 1 || waiting[0].Feeds[0] != gemURL {
		t.Errorf("waiting certificates = %+v", waiting)
	}
	var counts, bobs api.Counts
	ada.do("GET", "/api/counts", nil, &counts)
	bob.do("GET", "/api/counts", nil, &bobs)
	if counts.Admin != 1 || bobs.Admin != 0 {
		t.Errorf("admin counts: ada %d, bob %d", counts.Admin, bobs.Admin)
	}

	path := "/api/admin/certs/" + url.PathEscape(f.Cert.Server)
	code, prob := bob.do("POST", path+"/trust", api.CertDecision{Fingerprint: f.Cert.Presented}, nil)
	expect(t, "a non-admin trusting", code, prob, 403, "not_admin")
	code, prob = ada.do("POST", path+"/trust", api.CertDecision{Fingerprint: f.Cert.Trusted}, nil)
	expect(t, "trusting another fingerprint than presented", code, prob, 409, "cert_moved")
	code, prob = ada.do("POST", path+"/trust", api.CertDecision{Fingerprint: f.Cert.Presented}, nil)
	expect(t, "the admin trusting it", code, prob, 204, "")
	code, prob = ada.do("POST", path+"/trust", api.CertDecision{Fingerprint: f.Cert.Presented}, nil)
	expect(t, "trusting it twice", code, prob, 404, "not_found")
	counts = api.Counts{}
	if ada.do("GET", "/api/counts", nil, &counts); counts.Admin != 0 {
		t.Errorf("admin count after trusting = %d", counts.Admin)
	}

	// Fetching resumes at once, not at the end of its backoff.
	p.sync()
	f = api.Feed{}
	bob.do("GET", "/api/feeds/"+itoa(ref.ID), nil, &f)
	if f.Status != "ok" || f.Cert != nil {
		t.Errorf("after trusting: status %q, review %+v", f.Status, f.Cert)
	}
	if got, _ := bob.all("/api/feeds/" + itoa(ref.ID) + "/twts"); len(got) != 2 {
		t.Errorf("after trusting: %d twts, want the new one too", len(got))
	}

	// Refusing keeps the old certificate: the feed stays unread.
	gem.SetCert(t, now.AddDate(1, 0, 0))
	clk.add(10 * time.Minute)
	if err := p.st.FetchDue(context.Background(), ref.ID, clk.now()); err != nil {
		t.Fatal(err)
	}
	p.sync()
	f = api.Feed{}
	bob.do("GET", "/api/feeds/"+itoa(ref.ID), nil, &f)
	if f.Cert == nil {
		t.Fatal("no review after the second change")
	}
	code, prob = ada.do("POST", path+"/keep", nil, nil)
	expect(t, "refusing it", code, prob, 204, "")
	pin, _, _ := store.Pins{S: p.st}.Pin(f.Cert.Server)
	if pin != f.Cert.Trusted {
		t.Error("refusing should keep the pinned certificate")
	}
}

// A feed nobody here follows can be looked at: the pod peeks at it once,
// and it shows its twts without joining anyone's timeline.
func TestPeek(t *testing.T) {
	p, fx, _, people := syncPod(t)
	ada := people["ada"]
	var f api.Feed
	code, prob := ada.do("POST", "/api/feeds/lookup", api.LookupRequest{URL: "file:///etc/passwd"}, nil)
	expect(t, "a bad URL", code, prob, 422, "bad_url")
	code, prob = ada.do("POST", "/api/feeds/lookup", api.LookupRequest{URL: fx.feed("lyse")}, &f)
	expect(t, "looking at lyse", code, prob, 200, "")
	if f.ID == 0 || f.Nick != "lyse" || f.Sub != "" || f.Twts == 0 || f.Status != "ok" {
		t.Fatalf("peeked feed: %+v", f)
	}
	twts, _ := ada.all("/api/feeds/" + itoa(f.ID) + "/twts")
	if len(twts) != f.Twts {
		t.Errorf("peeked twts: %d of %d", len(twts), f.Twts)
	}
	for _, tw := range twts {
		if !tw.State.Read {
			t.Errorf("a peeked twt is news: %q", tw.Raw)
		}
	}
	if tl, _ := ada.all("/api/timeline"); len(tl) != 0 {
		t.Errorf("peeked twts in the timeline: %d", len(tl))
	}
	// Looking again soon doesn't fetch again; the scheduler leaves it be.
	hits := fx.counts()["/lyse/twtxt.txt"]
	ada.do("POST", "/api/feeds/lookup", api.LookupRequest{URL: fx.feed("lyse")}, &f)
	p.sync()
	if got := fx.counts()["/lyse/twtxt.txt"]; got != hits {
		t.Errorf("fetched %d more times", got-hits)
	}
}

// A muted conversation leaves the lists it was in, and comes back.
func TestMuteThread(t *testing.T) {
	p, fx, _, people := syncPod(t)
	ada := people["ada"]
	for _, f := range fixtures.Follows {
		ada.follow(fx.feed(f[1]), f[0])
	}
	p.sync()
	tl, _ := ada.all("/api/timeline")
	var deep api.Twt
	for _, tw := range tl {
		if tw.ReplyCount >= 3 && tw.Parent == "" {
			deep = tw
		}
	}
	inThread := func(items []api.Twt) int {
		n := 0
		for _, tw := range items {
			if tw.Root == deep.Hash {
				n++
			}
		}
		return n
	}
	if inThread(tl) < 4 {
		t.Fatal("no deep thread")
	}
	var reply string
	for _, tw := range tl {
		if tw.Root == deep.Hash && tw.Hash != deep.Hash {
			reply = tw.Hash
		}
	}
	code, prob := ada.do("PUT", "/api/threads/"+reply+"/mute", nil, nil) // by any twt in it
	expect(t, "muting", code, prob, 204, "")
	tl, _ = ada.all("/api/timeline")
	if n := inThread(tl); n != 0 {
		t.Errorf("%d twts of the muted conversation in the timeline", n)
	}
	var th api.Thread
	ada.do("GET", "/api/threads/"+deep.Hash, nil, &th)
	if !th.Muted || th.Size < 4 {
		t.Errorf("opened, the muted thread: muted %v, size %d", th.Muted, th.Size)
	}
	var m api.Mutes
	ada.do("GET", "/api/mutes", nil, &m)
	if len(m.Threads) != 1 || m.Threads[0].Root != deep.Hash || m.Threads[0].Twt == nil {
		t.Errorf("mutes: %+v", m.Threads)
	}
	ada.do("PUT", "/api/mutes/"+itoa(deep.Feed.ID), nil, nil)
	ada.do("GET", "/api/mutes", nil, &m)
	if len(m.Feeds) != 1 || m.Feeds[0].ID != deep.Feed.ID {
		t.Errorf("muted feeds: %+v", m.Feeds)
	}
	// Its page, and its twts there (the one place they still show), say
	// it's muted.
	mutedAs := func() (page, twts bool) {
		var f api.Feed
		ada.do("GET", "/api/feeds/"+itoa(deep.Feed.ID), nil, &f)
		items, _ := ada.all("/api/feeds/" + itoa(deep.Feed.ID) + "/twts")
		return f.Muted, len(items) > 0 && items[0].Feed.Muted
	}
	if page, twts := mutedAs(); !page || !twts {
		t.Errorf("muted, the feed's page says muted %v, its twts %v", page, twts)
	}
	ada.do("DELETE", "/api/mutes/"+itoa(deep.Feed.ID), nil, nil)
	if page, twts := mutedAs(); page || twts {
		t.Errorf("unmuted, the feed's page says muted %v, its twts %v", page, twts)
	}
	ada.do("DELETE", "/api/threads/"+deep.Hash+"/mute", nil, nil)
	tl, _ = ada.all("/api/timeline")
	if inThread(tl) < 4 {
		t.Error("the conversation should be back")
	}
}

// Marking a view read covers all it shows: a conversation's dot counts the
// twts in it by people the viewer doesn't follow, so conversations and a
// thread take those in too. What's elsewhere stays unread.
func TestMarkViewsRead(t *testing.T) {
	p, fx, _, people := syncPod(t)
	ada, bob := people["ada"], people["bob"]
	for _, f := range fixtures.Follows {
		ada.follow(fx.feed(f[1]), f[0])
	}
	p.sync()
	tl, _ := ada.all("/api/timeline")
	ada.do("POST", "/api/read", api.ReadRequest{View: "timeline"}, nil)
	ada.do("POST", "/api/read", api.ReadRequest{View: "mentions"}, nil)
	// Two conversations others started, in the timeline.
	var one, two api.Twt
	for _, tw := range tl {
		switch {
		case tw.Feed.Local || tw.Parent != "":
		case one.Hash == "":
			one = tw
		case two.Hash == "" && tw.Feed.ID != one.Feed.ID:
			two = tw
		}
	}
	if two.Hash == "" {
		t.Fatal("want two conversations by two people")
	}
	mark := func(req api.ReadRequest) int {
		t.Helper()
		var n map[string]int
		code, prob := ada.do("POST", "/api/read", req, &n)
		expect(t, "marking "+req.View, code, prob, 200, "")
		return n["marked"]
	}
	dots := func() map[string]int {
		t.Helper()
		out := map[string]int{}
		path := "/api/conversations"
		for {
			var page api.Page[api.Conversation]
			if code, prob := ada.do("GET", path, nil, &page); code != 200 {
				t.Fatalf("conversations: %d %v", code, prob)
			}
			for _, c := range page.Items {
				if c.Unread > 0 {
					out[c.RootHash] = c.Unread
				}
			}
			if page.Next == "" {
				return out
			}
			path = "/api/conversations?before=" + url.QueryEscape(page.Next)
		}
	}
	if d := dots(); len(d) != 0 {
		t.Fatalf("everything read, the dots say %v", d)
	}

	// Bob, whom ada doesn't follow, answers both; bob's own twt is in no
	// conversation of hers.
	bob.post(api.PostRequest{Text: "One", ReplyTo: one.Hash})
	bob.post(api.PostRequest{Text: "Two", ReplyTo: two.Hash})
	apart := bob.post(api.PostRequest{Text: "Apart"})
	mark(api.ReadRequest{Hashes: []string{one.Hash}, Unread: true})
	if d := dots(); d[one.Root] != 2 || d[two.Root] != 1 {
		t.Fatalf("dots = %v, want 2 and 1", d)
	}
	if n := mark(api.ReadRequest{View: "thread", Hash: one.Hash}); n != 2 {
		t.Errorf("marked %d of the first conversation, want 2", n)
	}
	if d := dots(); len(d) != 1 || d[two.Root] != 1 {
		t.Errorf("after the first conversation, dots = %v, want the second's", d)
	}
	mark(api.ReadRequest{Hashes: []string{one.Hash}, Unread: true})
	if n := mark(api.ReadRequest{View: "conversations"}); n != 2 {
		t.Errorf("marked %d in conversations, want 2", n)
	}
	if d := dots(); len(d) != 0 {
		t.Errorf("conversations read, dots = %v", d)
	}
	var counts api.Counts
	ada.do("GET", "/api/counts", nil, &counts)
	if counts.Pod != 1 || counts.Timeline != 0 {
		t.Errorf("counts = %+v, want only bob's twt apart", counts)
	}
	if n := mark(api.ReadRequest{View: "thread", Hash: "nosuchhash"}); n != 0 {
		t.Errorf("marked %d of no conversation", n)
	}

	// A feed, and the bookmarks.
	mark(api.ReadRequest{Hashes: []string{one.Hash, two.Hash}, Unread: true})
	ada.do("PUT", "/api/twts/"+one.Hash+"/bookmark", nil, nil)
	if n := mark(api.ReadRequest{View: "feed", FeedID: two.Feed.ID}); n != 1 {
		t.Errorf("marked %d of a feed, want 1", n)
	}
	if n := mark(api.ReadRequest{View: "bookmarks"}); n != 1 {
		t.Errorf("marked %d bookmarks, want 1", n)
	}
	if n := mark(api.ReadRequest{View: "feed", FeedID: apart.Feed.ID}); n != 1 {
		t.Errorf("marked %d of bob's, want 1", n)
	}
	code, prob := ada.do("POST", "/api/read", api.ReadRequest{View: "feed", FeedID: 999}, nil)
	expect(t, "a feed that isn't", code, prob, 404, "not_found")
	code, prob = ada.do("POST", "/api/read", api.ReadRequest{View: "everything"}, nil)
	expect(t, "a view that isn't", code, prob, 422, "bad_view")
}

// Unread lists every twt the badges count, once, wherever its date puts it
// in the timeline: a feed elsewhere can bring one written months ago.
func TestUnread(t *testing.T) {
	p, _, clk, people := syncPod(t)
	ada, bob := people["ada"], people["bob"]
	base := clk.now().UTC()
	line := func(ago time.Duration, text string) string {
		return twtxt.FormatTwtLine(base.Add(-ago), text) + "\n"
	}
	unread := func(what string, want ...string) {
		t.Helper()
		got, _ := ada.all("/api/unread")
		var texts []string
		for _, tw := range got {
			if tw.State.Read {
				t.Errorf("%s: %q is listed, but read", what, tw.Raw)
			}
			texts = append(texts, tw.Snippet)
		}
		if !slices.Equal(texts, want) {
			t.Errorf("%s: unread lists %q, want %q", what, texts, want)
		}
		var c api.Counts
		if ada.do("GET", "/api/counts", nil, &c); c.Unread != len(want) {
			t.Errorf("%s: unread counts %d, want %d", what, c.Unread, len(want))
		}
	}

	h := newChangingHost(t)
	day := 24 * time.Hour
	h.set(map[string]string{"/twtxt.txt": line(2*day, "Known")})
	f := ada.follow(h.url)
	p.sync()
	unread("a feed's history")

	// Three at once: one written long before the feed's others.
	heard, stop := p.s.hub.Subscribe(p.userID("ada"))
	defer stop()
	grew := func(what string, count int, views ...string) {
		t.Helper()
		if _, ok := waitFor(heard, time.Second, func(e events.Event) bool {
			n, ok := e.Data.(api.TwtsNew)
			return ok && n.Count == count && slices.Equal(n.Views, views)
		}); !ok {
			t.Errorf("%s: ada didn't hear of %d new in %v", what, count, views)
		}
	}
	h.set(map[string]string{"/twtxt.txt": line(200*day, "Late") + line(2*day, "Known") + line(day, "Yesterday") + line(time.Hour, "Fresh")})
	clk.add(6 * time.Minute)
	p.sync()
	grew("from the feed", 3, "timeline", "unread")
	unread("three new", "Fresh", "Yesterday", "Late")

	// Bob, whom ada doesn't follow, writes to her: in her mentions and the
	// pod's list, and here once. Her own twts are read.
	hello := bob.post(api.PostRequest{Text: "@<ada " + ada.ownFeed().URL + "> hello"})
	grew("on the pod", 1, "pod", "unread")
	grew("the mention", 1, "mentions")
	ada.post(api.PostRequest{Text: "Mine"})
	unread("a mention too", hello.Snippet, "Fresh", "Yesterday", "Late")

	// Reading one takes it out, and marking it unread brings it back.
	ada.do("PUT", "/api/twts/"+hello.Hash+"/read", nil, nil)
	unread("one read", "Fresh", "Yesterday", "Late")
	ada.do("DELETE", "/api/twts/"+hello.Hash+"/read", nil, nil)

	// What the other lists leave out, this one does.
	ada.do("PUT", "/api/mutes/"+itoa(f.ID), nil, nil)
	unread("the feed muted", hello.Snippet)
	ada.do("DELETE", "/api/mutes/"+itoa(f.ID), nil, nil)
	ada.do("PUT", "/api/threads/"+hello.Hash+"/mute", nil, nil)
	unread("the conversation muted", "Fresh", "Yesterday", "Late")
	ada.do("DELETE", "/api/threads/"+hello.Hash+"/mute", nil, nil)

	// Marking it read leaves nothing for any badge to count.
	var n map[string]int
	code, prob := ada.do("POST", "/api/read", api.ReadRequest{View: "unread"}, &n)
	expect(t, "marking unread", code, prob, 200, "")
	if n["marked"] != 4 {
		t.Errorf("marked %d, want 4", n["marked"])
	}
	unread("all read")
	var c api.Counts
	if ada.do("GET", "/api/counts", nil, &c); c != (api.Counts{}) {
		t.Errorf("all read, the counts are %+v", c)
	}
}

// A twt deleted before it's read takes its count with it, in the tabs
// already open: the badge must not say 1 with nothing behind it. A feed
// elsewhere that drops a lot at once, as one that rotates, says so once.
func TestDeletedTwtsLeaveTheCounts(t *testing.T) {
	p, _, clk, people := syncPod(t)
	ada, bob := people["ada"], people["bob"]
	heard, stop := p.s.hub.Subscribe(p.userID("ada"))
	defer stop()
	counts := func(what string, want api.Counts) {
		t.Helper()
		var got []api.Counts
		if _, ok := waitFor(heard, time.Second, func(e events.Event) bool {
			c, ok := e.Data.(api.Counts)
			if ok {
				got = append(got, c)
			}
			return ok && c == want
		}); !ok {
			t.Errorf("%s: ada heard the counts %+v, want %+v", what, got, want)
		}
		var now api.Counts
		if ada.do("GET", "/api/counts", nil, &now); now != want {
			t.Errorf("%s: the counts are %+v, want %+v", what, now, want)
		}
	}

	h := newChangingHost(t)
	base := clk.now().UTC()
	old := twtxt.FormatTwtLine(base.Add(-time.Hour), "Before ada followed") + "\n"
	h.set(map[string]string{"/twtxt.txt": old})
	ada.follow(h.url)
	p.sync()
	fetch := func(body string) {
		t.Helper()
		h.set(map[string]string{"/twtxt.txt": body})
		clk.add(6 * time.Minute)
		p.sync()
	}
	many := old
	for i := range 100 {
		many += twtxt.FormatTwtLine(base.Add(time.Duration(i)*time.Second), fmt.Sprintf("Oops %d", i)) + "\n"
	}
	fetch(many)
	counts("new elsewhere", api.Counts{Timeline: 100, Unread: 100})
	fetch(old)
	counts("deleted elsewhere", api.Counts{})

	// One who doesn't follow the feed, but was mentioned in it.
	hello := bob.post(api.PostRequest{Text: "@<ada " + ada.ownFeed().URL + "> hello"})
	counts("new on the pod", api.Counts{Mentions: 1, Pod: 1, Unread: 1})
	if code, prob := bob.do("DELETE", "/api/twts/"+hello.Hash, nil, nil); code != 204 {
		t.Fatalf("delete: %d %v", code, prob)
	}
	counts("deleted on the pod", api.Counts{})
}

// A link gets its page's card, fetched once by the pod, which arrives
// live; a link to a twt's permalink quotes the twt.
func TestEmbeds(t *testing.T) {
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = fmt.Fprint(w, `<!doctype html><html><head><title>Fallback</title>
<meta property="og:title" content="Archive Feeds &amp; you">
<meta property="og:site_name" content="twtxt.dev">
<meta property="og:description" content="How feeds   rotate
 into archives.">
<meta property="og:image" content="/card.png">
</head><body>never read</body></html>`)
	}))
	t.Cleanup(page.Close)
	p, _, _, people := syncPod(t, func(c *config.Config) {})
	ada, bob := people["ada"], people["bob"]
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go p.s.runPreviews(ctx)

	ada.follow("http://pod.test/~bob/twtxt.txt")
	bob.follow("http://pod.test/~ada/twtxt.txt")
	var mine api.Twt
	if code, prob := ada.do("POST", "/api/twts", api.PostRequest{Text: "Read this: " + page.URL + "/exts/archive-feeds.html"}, &mine); code != 201 {
		t.Fatalf("post: %d %v", code, prob)
	}
	events, stop := p.s.hub.Subscribe(p.userID("bob"))
	defer stop()

	var got api.Twt
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		bob.do("GET", "/api/twts/"+mine.Hash, nil, &got)
		if len(got.Embeds) > 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if len(got.Embeds) != 1 || got.Embeds[0].Kind != "link" {
		t.Fatalf("embeds: %+v", got.Embeds)
	}
	l := got.Embeds[0].Link
	if l.Title != "Archive Feeds & you" || l.Site != "twtxt.dev" || l.Description != "How feeds rotate into archives." ||
		!strings.HasPrefix(l.Image, "/img?") {
		t.Errorf("card: %+v", l)
	}
	// Bob is reading: the card reached him live.
	live := false
	for !live {
		select {
		case e := <-events:
			if c, ok := e.Data.(api.TwtChanged); ok && e.Name == api.EventTwtUpdated && c.Hash == mine.Hash && c.Twt != nil && len(c.Twt.Embeds) == 1 {
				live = true
			}
		case <-time.After(2 * time.Second):
			t.Fatal("no twt.updated with the card")
		}
	}

	// Bob quotes ada's twt by its permalink.
	var quote api.Twt
	bob.do("POST", "/api/twts", api.PostRequest{Text: "So true → http://pod.test/~ada/" + mine.Hash}, &quote)
	got = api.Twt{}
	ada.do("GET", "/api/twts/"+quote.Hash, nil, &got)
	if len(got.Embeds) != 1 || got.Embeds[0].Kind != "twt" || got.Embeds[0].Twt.Hash != mine.Hash || len(got.Embeds[0].Twt.Embeds) != 0 {
		t.Errorf("quote embeds: %+v", got.Embeds)
	}
	// Or by its conversation's link here, what Copy link gives for a twt
	// from elsewhere.
	var byConv api.Twt
	bob.do("POST", "/api/twts", api.PostRequest{Text: "Same → http://pod.test/t/" + mine.Hash}, &byConv)
	got = api.Twt{}
	ada.do("GET", "/api/twts/"+byConv.Hash, nil, &got)
	if len(got.Embeds) != 1 || got.Embeds[0].Kind != "twt" || got.Embeds[0].Twt.Hash != mine.Hash {
		t.Errorf("conversation-link quote embeds: %+v", got.Embeds)
	}
	// A feed link, or a page without a card, gets none.
	var plain api.Twt
	ada.do("POST", "/api/twts", api.PostRequest{Text: "Follow " + page.URL + "/twtxt.txt"}, &plain)
	got = api.Twt{}
	ada.do("GET", "/api/twts/"+plain.Hash, nil, &got)
	if len(got.Embeds) != 0 {
		t.Errorf("a feed link got a card: %+v", got.Embeds)
	}
}

// A link to a YouTube video shows the video straight away, its still
// through the image proxy; its title comes from YouTube's oEmbed endpoint,
// not the page. The first other page linked keeps its card, after it.
func TestVideoEmbeds(t *testing.T) {
	asked := make(chan string, 4)
	oembed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked <- r.URL.Query().Get("url")
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"title":"Big Buck Bunny","author_name":"Blender","provider_name":"YouTube","thumbnail_url":"https://i.ytimg.com/vi/aqz-KE-bpKQ/hqdefault.jpg"}`)
	}))
	t.Cleanup(oembed.Close)
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = fmt.Fprint(w, `<!doctype html><head><title>Plain text, forever</title></head>`)
	}))
	t.Cleanup(page.Close)
	p, _, _, people := syncPod(t, func(c *config.Config) {})
	p.s.previews.oEmbed = oembed.URL + "/oembed"
	ada := people["ada"]

	var mine api.Twt
	text := "Watch https://youtu.be/aqz-KE-bpKQ?t=1m5s then read " + page.URL + "/essay and https://youtu.be/YE7VzlLtp-4"
	if code, prob := ada.do("POST", "/api/twts", api.PostRequest{Text: text}, &mine); code != 201 {
		t.Fatalf("post: %d %v", code, prob)
	}
	if len(mine.Embeds) == 0 || mine.Embeds[0].Kind != "video" {
		t.Fatalf("embeds: %+v", mine.Embeds)
	}
	v := mine.Embeds[0].Video
	if v.Provider != "youtube" || v.ID != "aqz-KE-bpKQ" || v.Start != 65 || v.Vertical || v.URL != "https://youtu.be/aqz-KE-bpKQ?t=1m5s" ||
		!strings.HasPrefix(v.Thumb, "/img?") || v.Title != "" {
		t.Errorf("video before its card: %+v", v)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go p.s.runPreviews(ctx)
	var got api.Twt
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		got = api.Twt{}
		ada.do("GET", "/api/twts/"+mine.Hash, nil, &got)
		if len(got.Embeds) == 2 && got.Embeds[0].Video != nil && got.Embeds[0].Video.Title != "" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	// One video a twt: the second YouTube link is neither a video nor a card.
	if len(got.Embeds) != 2 || got.Embeds[0].Kind != "video" || got.Embeds[0].Video.Title != "Big Buck Bunny" ||
		got.Embeds[1].Kind != "link" || got.Embeds[1].Link.Title != "Plain text, forever" {
		t.Fatalf("embeds: %+v", got.Embeds)
	}
	if u := <-asked; u != "https://www.youtube.com/watch?v=aqz-KE-bpKQ" {
		t.Errorf("oEmbed asked about %q", u)
	}

	// A card fetched from YouTube's page before videos had their own, in
	// Europe its cookie consent page, gives no title.
	consent := "https://www.youtube.com/shorts/YE7VzlLtp-4"
	if err := p.s.st.PutPreview(context.Background(), store.Preview{URL: consent, Status: "ok", Site: "consent.youtube.com",
		Title: "Before you continue to YouTube", FetchedAt: time.Now().UnixMilli()}); err != nil {
		t.Fatal(err)
	}
	var short api.Twt
	ada.do("POST", "/api/twts", api.PostRequest{Text: consent}, &short)
	if len(short.Embeds) != 1 || short.Embeds[0].Video == nil || !short.Embeds[0].Video.Vertical || short.Embeds[0].Video.Title != "" {
		t.Errorf("short: %+v", short.Embeds)
	}
	if len(short.Body) != 1 || len(short.Body[0].C) != 1 || short.Body[0].C[0].T != "link" {
		t.Errorf("a video's link stays in the body: %+v", short.Body)
	}
}

// A card lasts a week: read after that, its page is fetched again, and a
// changed card replaces it. A page that fails then keeps the card it had.
func TestPreviewRefresh(t *testing.T) {
	var mu sync.Mutex
	title, status := "First title", 200
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if status != 200 {
			http.Error(w, "down", status)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = fmt.Fprintf(w, `<head><meta property="og:title" content="%s"></head>`, title)
	}))
	t.Cleanup(page.Close)
	set := func(t string, s int) { mu.Lock(); title, status = t, s; mu.Unlock() }
	p, _, clk, people := syncPod(t)
	ada := people["ada"]
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go p.s.runPreviews(ctx)

	link := page.URL + "/post"
	var mine api.Twt
	ada.do("POST", "/api/twts", api.PostRequest{Text: "Read " + link}, &mine)
	card := func(want string) {
		t.Helper()
		var got api.Twt
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			got = api.Twt{}
			ada.do("GET", "/api/twts/"+mine.Hash, nil, &got)
			if len(got.Embeds) == 1 && got.Embeds[0].Link != nil && got.Embeds[0].Link.Title == want {
				return
			}
		}
		t.Fatalf("card: %+v, want %q", got.Embeds, want)
	}
	fetchedAt := func() int64 {
		pv, _ := p.s.st.Previews(ctx, []string{link})
		return pv[link].FetchedAt
	}
	card("First title")

	// Within the week, a changed page isn't fetched again.
	set("Second title", 200)
	clk.add(6 * 24 * time.Hour)
	first := fetchedAt()
	card("First title")
	time.Sleep(100 * time.Millisecond)
	if fetchedAt() != first {
		t.Error("fetched again within the week")
	}

	// After it, it is, and the new card shows.
	clk.add(2 * 24 * time.Hour)
	card("Second title")

	// A failure keeps the card, as fetched now.
	set("", 503)
	clk.add(8 * 24 * time.Hour)
	before := fetchedAt()
	for deadline := time.Now().Add(5 * time.Second); fetchedAt() == before && time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		ada.do("GET", "/api/twts/"+mine.Hash, nil, nil)
	}
	if fetchedAt() == before {
		t.Fatal("not fetched again after a week")
	}
	card("Second title")
}

// The pod's own pages last an hour: they change with its admin page.
func TestPreviewStale(t *testing.T) {
	p, _, clk, _ := syncPod(t)
	now := clk.now().UnixMilli()
	clk.add(2 * time.Hour)
	if !p.s.previewStale("http://pod.test/", now) || !p.s.previewStale("http://POD.test/~ada", now) {
		t.Error("the pod's own page, two hours on, should be stale")
	}
	if p.s.previewStale("https://example.com/", now) {
		t.Error("another site's page, two hours on, shouldn't be")
	}
	clk.add(7 * 24 * time.Hour)
	if !p.s.previewStale("https://example.com/", now) {
		t.Error("another site's page, a week on, should be")
	}
}
