// Command mocksnap writes the mock API's data for the web client's
// prototype (web/src/mocks/data): twtxter's fixture feeds plus a small
// home pod, as the viewer "ada" sees them, with real twt hashes, threads,
// handles and rich text. Run it with `make mocksnap`.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"git.mills.io/fastidious/twtxter-web/internal/api"
	"git.mills.io/fastidious/twtxter-web/internal/richtext"
	"git.mills.io/fastidious/twtxter-web/internal/video"
	"git.mills.io/fastidious/twtxter/avatar"
	"git.mills.io/fastidious/twtxter/fixtures"
	"git.mills.io/fastidious/twtxter/twtxt"
)

type feed struct {
	id        int64
	key       string // fixture or extra id, "me" for the viewer
	url       string
	hashURL   string
	meta      twtxt.Metadata
	twts      []twtxt.Twt
	archive   []twtxt.Twt
	sub       string
	status    string
	errText   string
	attention string
	avatar    []byte
	desc      string
}

type twt struct {
	f        *feed
	hash     string
	ver      int
	created  time.Time
	tsRaw    string
	text     string
	subject  *twtxt.Subject
	parent   string
	root     string
	archived bool
}

// snapshot is the mock API's whole world.
type snapshot struct {
	GeneratedAt int64                      `json:"generatedAt"`
	SessionEnd  int64                      `json:"sessionEnd"`
	Pod         api.Pod                    `json:"pod"`
	User        api.User                   `json:"user"`
	Settings    api.Settings               `json:"settings"`
	Feeds       []api.Feed                 `json:"feeds"`
	FeedFollows map[int64][]int64          `json:"feedFollows"`
	Twts        []mockTwt                  `json:"twts"`
	Held        *mockTwt                   `json:"held,omitempty"`
	HoldIn      int                        `json:"holdIn"`
	Suggestions []api.Suggestion           `json:"suggestions"`
	Bookmarks   []string                   `json:"bookmarks"`
	Previews    map[string]api.LinkPreview `json:"previews"`
}

type mockTwt struct {
	api.Twt
	Reply       api.ReplyPrefill `json:"reply"`
	BranchReply api.ReplyPrefill `json:"branchReply"`
}

func main() {
	out := flag.String("out", "web/src/mocks/data", "output directory")
	at := flag.Int64("at", 0, "the snapshot's clock, as Unix milliseconds (default now). Twt times are relative to it, so\nthe generatedAt of an earlier snapshot gives the same twts and hashes")
	flag.Parse()
	now := time.Now()
	if *at != 0 {
		now = time.UnixMilli(*at)
	}
	if err := run(*out, now.UTC().Truncate(time.Second)); err != nil {
		log.Fatal(err)
	}
}

func run(out string, now time.Time) error {
	meURL := podURL + "/~ada/twtxt.txt"
	fx := fixtures.NewVirtual(meURL, now)
	w := &world{now: now, meURL: meURL, fx: fx, byURL: map[string]*feed{}, byHash: map[string]*twt{}, images: map[string]string{}, files: map[string][]byte{}}
	if err := w.load(); err != nil {
		return err
	}
	w.index()
	snap := w.snapshot()

	img := filepath.Join(out, "img")
	if err := os.RemoveAll(img); err != nil {
		return err
	}
	if err := os.MkdirAll(img, 0o755); err != nil {
		return err
	}
	for name, b := range w.files {
		if err := os.WriteFile(filepath.Join(img, name), b, 0o644); err != nil {
			return err
		}
	}
	b, err := json.Marshal(snap)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(out, "snapshot.json"), b, 0o644); err != nil {
		return err
	}
	fmt.Printf("mocksnap: %d feeds, %d twts, %d images, %d KB\n", len(snap.Feeds), len(snap.Twts), len(w.files), len(b)/1024)
	return nil
}

type world struct {
	now    time.Time
	meURL  string
	fx     *fixtures.Server
	feeds  []*feed
	byURL  map[string]*feed
	twts   []*twt
	byHash map[string]*twt
	kids   map[string][]*twt
	byName map[string]string // extra twt name → hash
	held   *twt
	images map[string]string // image URL → mock file
	files  map[string][]byte // mock file → bytes
	nicks  map[string][]*feed
}

// get fetches a fixture URL in process.
func (w *world) get(url string) (int, []byte, string) {
	rec := httptest.NewRecorder()
	w.fx.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, url, nil))
	res := rec.Result()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, b, res.Header.Get("Location")
}

func (w *world) add(f *feed) {
	f.id = int64(len(w.feeds) + 1)
	w.feeds = append(w.feeds, f)
	w.byURL[twtxt.NormalizeFeedURL(f.url)] = f
}

func (w *world) urlOf(id string) string {
	if id == "me" {
		return w.meURL
	}
	for _, e := range extraFeeds {
		if e.id == id {
			return e.url
		}
	}
	return w.fx.URL(id)
}

func (w *world) load() error {
	// The viewer.
	me := &feed{key: "me", url: w.meURL, sub: "own", status: "ok"}
	own := twtxt.ParseBytes(w.fx.OwnFeed("ada"))
	me.meta, me.twts = own.Meta, own.Twts
	for _, e := range extraFeeds {
		if e.followed {
			me.meta.Add("follow", e.nick+" "+e.url)
		}
	}
	w.add(me)

	// The fixtures, fetched like a client would.
	ids := []string{}
	for _, f := range fixtures.Follows {
		ids = append(ids, f[1])
	}
	ids = append(ids, "stranger")
	for _, id := range ids {
		f := &feed{key: id, url: w.fx.URL(id), sub: "follow", status: "ok"}
		if id == "stranger" {
			f.sub = "peek"
		}
		code, b, loc := w.get(f.url)
		switch {
		case code == http.StatusMovedPermanently:
			f.attention = "redirect"
			f.errText = "Moved permanently to " + loc
			_, b, _ = w.get(loc)
		case code != http.StatusOK:
			f.status, f.errText = "gone", fmt.Sprintf("%d %s", code, http.StatusText(code))
			b = nil
		}
		p := twtxt.ParseBytes(b)
		f.meta = p.Meta
		for _, t := range p.Twts {
			if !strings.HasPrefix(t.Text, "Older twt number") {
				f.twts = append(f.twts, t)
			}
		}
		if prev, ok := p.Meta.Prev(); ok {
			if code, ab, _ := w.get(twtxt.ResolveURL(f.url, prev.File)); code == http.StatusOK {
				f.archive = twtxt.ParseBytes(ab).Twts
			}
		}
		if a := p.Meta.Avatar(f.url); a != "" {
			if code, ab, _ := w.get(strings.SplitN(a, "#", 2)[0]); code == http.StatusOK {
				f.avatar = ab
			}
		}
		w.add(f)
	}
	if code, b, _ := w.get(w.fx.URL("lyse")); code == http.StatusOK {
		_ = b // lyse's image is the fixture sunset
	}

	// The home pod and other extra feeds.
	for _, e := range extraFeeds {
		f := &feed{key: e.id, url: e.url, status: "ok", desc: e.desc}
		if e.followed {
			f.sub = "follow"
		}
		f.meta.Add("nick", e.nick)
		f.meta.Add("url", e.url)
		f.meta.Add("description", e.desc)
		for _, l := range e.links {
			f.meta.Add("link", l[0]+" "+l[1])
		}
		for _, id := range e.follows {
			nick := id
			if id == "me" {
				nick = "ada"
			}
			f.meta.Add("follow", nick+" "+w.urlOf(id))
		}
		w.add(f)
	}

	// Extra twts, hashed as they are written so later ones can reply.
	w.byName = map[string]string{}
	for _, sp := range extraTwts {
		f := w.byURL[twtxt.NormalizeFeedURL(w.urlOf(sp.who))]
		text := w.expand(sp.text)
		loc := time.UTC
		if sp.tz != 0 {
			loc = time.FixedZone("", sp.tz*3600)
		}
		ts := w.now.Add(-sp.ago).In(loc).Truncate(time.Second)
		hash, _ := twtxt.Hash(w.hashURLOf(f), ts, text)
		w.byName[sp.name] = hash
		f.twts = append(f.twts, twtxt.Twt{Created: ts, TSRaw: twtxt.FormatTimestamp(ts), Text: text})
	}

	// Everyday history, already read.
	for i, line := range history {
		f := w.byURL[twtxt.NormalizeFeedURL(w.urlOf(historyFeeds[i%len(historyFeeds)]))]
		ts := w.now.Add(-(26*time.Hour + time.Duration(i)*5*time.Hour + time.Duration(i%3)*37*time.Minute)).Truncate(time.Second)
		f.twts = append(f.twts, twtxt.Twt{Created: ts, TSRaw: twtxt.FormatTimestamp(ts), Text: line})
	}

	// The viewer's held twt.
	ts := w.now.Add(-25 * time.Second)
	text := w.expand(heldText)
	hash, ver := twtxt.Hash(w.meURL, ts, text)
	w.held = &twt{f: me, hash: hash, ver: ver, created: ts, tsRaw: twtxt.FormatTimestamp(ts), text: text}

	// Images: the fixture sunset and the frost photo.
	if code, b, _ := w.get("http://media.example/sunset.png"); code == http.StatusOK {
		w.images["http://media.example/sunset.png"] = "img-sunset.png"
		w.files["img-sunset.png"] = b
	}
	w.images[podURL+"/media/frost.jpg"] = "img-frost.jpg"
	w.files["img-frost.jpg"] = frostPhoto()
	// The video's still, as YouTube serves it: the mock asks YouTube for
	// nothing until a video plays.
	if v, ok := video.Parse("https://www.youtube.com/watch?v=aqz-KE-bpKQ"); ok {
		w.images[v.Thumb()] = "img-video.jpg"
		w.files["img-video.jpg"] = videoStill()
	}

	for _, f := range w.feeds {
		name := fmt.Sprintf("av-%d.png", f.id)
		if f.avatar == nil {
			f.avatar = defaultAvatar(f.url, authorColor(avatar.Seed(f.url)))
		}
		w.files[name] = f.avatar
	}
	return nil
}

func (w *world) hashURLOf(f *feed) string {
	if u := f.meta.URLs(); len(u) > 0 {
		return u[0]
	}
	return f.url
}

// expand fills in {{h:name}} and {{m:id}}.
func (w *world) expand(text string) string {
	for strings.Contains(text, "{{h:") {
		i := strings.Index(text, "{{h:")
		j := strings.Index(text[i:], "}}") + i
		text = text[:i] + w.byName[text[i+4:j]] + text[j+2:]
	}
	for strings.Contains(text, "{{m:") {
		i := strings.Index(text, "{{m:")
		j := strings.Index(text[i:], "}}") + i
		id := text[i+4 : j]
		nick := id
		if id == "me" {
			nick = "ada"
		}
		text = text[:i] + "@<" + nick + " " + w.urlOf(id) + ">" + text[j+2:]
	}
	return text
}

func (w *world) index() {
	for _, f := range w.feeds {
		f.hashURL = w.hashURLOf(f)
		add := func(t twtxt.Twt, archived bool) {
			hash, ver := twtxt.Hash(f.hashURL, t.Created, t.Text)
			if _, dup := w.byHash[hash]; dup {
				return
			}
			tw := &twt{f: f, hash: hash, ver: ver, created: t.Created, tsRaw: t.TSRaw, text: t.Text, subject: twtxt.SubjectOf(t.Text), archived: archived}
			if tw.subject != nil {
				tw.parent = tw.subject.Hash
			}
			w.twts = append(w.twts, tw)
			w.byHash[hash] = tw
		}
		for _, t := range f.twts {
			add(t, false)
		}
		for _, t := range f.archive {
			add(t, true)
		}
	}
	w.kids = map[string][]*twt{}
	for _, t := range w.twts {
		if t.parent != "" {
			w.kids[t.parent] = append(w.kids[t.parent], t)
		}
		t.root = w.rootOf(t)
	}
	if w.held.subject = twtxt.SubjectOf(w.held.text); w.held.subject != nil {
		w.held.parent = w.held.subject.Hash
	}
	w.held.root = w.rootOf(w.held)
	w.nicks = map[string][]*feed{}
	for _, f := range w.feeds {
		n := strings.ToLower(w.nickOf(f))
		w.nicks[n] = append(w.nicks[n], f)
	}
	sort.SliceStable(w.twts, func(i, j int) bool { return w.twts[i].created.After(w.twts[j].created) })
}

func (w *world) rootOf(t *twt) string {
	root, h := t.hash, t.parent
	seen := map[string]bool{t.hash: true}
	for h != "" && !seen[h] {
		seen[h] = true
		root = h
		p := w.byHash[h]
		if p == nil {
			break
		}
		h = p.parent
	}
	return root
}

func (w *world) nickOf(f *feed) string {
	if n := f.meta.Nick(); n != "" {
		return n
	}
	for _, fl := range fixtures.Follows {
		if w.fx.URL(fl[1]) == f.url {
			return fl[0]
		}
	}
	return hostOf(f.url)
}

func hostOf(u string) string {
	if i := strings.Index(u, "://"); i >= 0 {
		u = u[i+3:]
	}
	if i := strings.IndexAny(u, "/:"); i >= 0 {
		u = u[:i]
	}
	return strings.TrimPrefix(u, "www.")
}

// handle is twtxter's: the domain, or host/path when a feed with the same
// nick lives on the same domain.
func (w *world) handle(f *feed) string {
	d := hostOf(f.url)
	for _, o := range w.nicks[strings.ToLower(w.nickOf(f))] {
		if o != f && hostOf(o.url) == d {
			s := f.url[strings.Index(f.url, "://")+3:]
			return strings.TrimSuffix(s, "/twtxt.txt")
		}
	}
	return d
}

func (w *world) ref(f *feed) api.FeedRef {
	return api.FeedRef{
		ID: f.id, URL: f.url, Nick: w.nickOf(f), Handle: w.handle(f),
		Ambiguous: len(w.nicks[strings.ToLower(w.nickOf(f))]) > 1,
		Avatar:    fmt.Sprintf("mock:av-%d.png", f.id),
		ColorSeed: avatar.Seed(f.url), Sub: f.sub,
		Local: strings.HasPrefix(f.url, podURL+"/~"),
		Bot:   f.meta.Type() == "bot" || f.meta.Type() == "rss",
	}
}

// unknownRef describes a feed only known from a mention or a follow.
func (w *world) unknownRef(nick, url string) api.FeedRef {
	if nick == "" {
		nick = hostOf(url)
	}
	name := fmt.Sprintf("av-u%x.png", avatar.Seed(url))
	if _, ok := w.files[name]; !ok {
		w.files[name] = defaultAvatar(url, authorColor(avatar.Seed(url)))
	}
	return api.FeedRef{URL: url, Nick: nick, Handle: hostOf(url), Avatar: "mock:" + name, ColorSeed: avatar.Seed(url)}
}

func (w *world) refFor(m twtxt.Mention) api.FeedRef {
	if f := w.byURL[twtxt.NormalizeFeedURL(m.URL)]; f != nil {
		return w.ref(f)
	}
	return w.unknownRef(m.Nick, m.URL)
}

// Mention implements richtext.Resolver.
func (w *world) Mention(m twtxt.Mention) api.Inline {
	if m.URL == "" {
		return api.Inline{T: "mention", Nick: m.Nick}
	}
	r := w.refFor(m)
	return api.Inline{T: "mention", Nick: r.Nick, URL: r.URL, FeedID: r.ID, Handle: r.Handle, Ambiguous: r.Ambiguous}
}

// Image implements richtext.Resolver.
func (w *world) Image(src string) string {
	if f, ok := w.images[src]; ok {
		return "mock:" + f
	}
	return src
}

func (w *world) nickFor(m twtxt.Mention) string { return w.refFor(m).Nick }

func (w *world) replyCount(hash string, seen map[string]bool) int {
	n := 0
	for _, k := range w.kids[hash] {
		if seen[k.hash] {
			continue
		}
		seen[k.hash] = true
		n += 1 + w.replyCount(k.hash, seen)
	}
	return n
}

func (w *world) dto(t *twt, sessionEnd time.Time, marks map[string]bool) mockTwt {
	own := t.f.key == "me"
	out := api.Twt{
		Hash: t.hash, HashVersion: t.ver, Feed: w.ref(t.f),
		CreatedAt: t.created.UnixMilli(), TsRaw: t.tsRaw,
		Root: t.root, Parent: t.parent,
		Body:       richtext.Body(t.text, w),
		Snippet:    richtext.Snippet(t.text, w.nickFor),
		Raw:        t.text,
		ReplyCount: w.replyCount(t.hash, map[string]bool{}),
		State: api.TwtState{
			Read: own || t.archived || t.created.Before(sessionEnd), Bookmarked: marks[t.hash],
			Own: own, Present: true, Archived: t.archived,
		},
	}
	if t.subject != nil && t.subject.Hash != "" {
		out.Subject = &api.Subject{Hash: t.subject.Hash}
	}
	prefix, _ := richtext.Addressing(t.text)
	for _, m := range twtxt.MentionsOf(prefix) {
		out.To = append(out.To, w.refFor(m))
	}
	for _, tok := range twtxt.ParseText(t.text).Tokens {
		if tok.Kind != twtxt.KLink {
			continue
		}
		// The first video goes first, as the pod has it; a video gets no card.
		if v, ok := video.Parse(tok.URL); ok {
			if len(out.Embeds) == 0 || out.Embeds[0].Kind != "video" {
				e := api.Embed{Kind: "video", Video: &api.Video{Provider: v.Provider, ID: v.ID, URL: tok.URL, Start: v.Start,
					Vertical: v.Vertical, Title: previews[tok.URL][1], Thumb: w.Image(v.Thumb())}}
				out.Embeds = append([]api.Embed{e}, out.Embeds...)
			}
			continue
		}
		if p, ok := previews[tok.URL]; ok {
			out.Embeds = append(out.Embeds, api.Embed{Kind: "link", Link: &api.LinkPreview{URL: tok.URL, Site: p[0], Title: p[1], Description: p[2]}})
		}
		if q := w.permalink(tok.URL); q != nil {
			d := w.dto(q, sessionEnd, marks).Twt
			d.Embeds = nil
			out.Embeds = append(out.Embeds, api.Embed{Kind: "twt", Twt: &d})
		}
	}
	return mockTwt{Twt: out, Reply: w.prefill(t, false), BranchReply: w.prefill(t, true)}
}

// permalink finds the twt a pod permalink (/~nick/hash) points at.
func (w *world) permalink(u string) *twt {
	if !strings.HasPrefix(u, podURL+"/~") {
		return nil
	}
	return w.byHash[u[strings.LastIndex(u, "/")+1:]]
}

// prefill is core.ReplyText and core.ReplyQuote.
func (w *world) prefill(t *twt, branch bool) api.ReplyPrefill {
	subject := t.hash
	if !branch && t.subject != nil && t.subject.Hash != "" {
		subject = t.subject.Hash
	}
	p := api.ReplyPrefill{Prefix: "(#" + subject + ") "}
	if t.f.key != "me" {
		p.Prefix += "@<" + w.nickOf(t.f) + " " + t.f.url + "> "
	}
	if !branch && t.subject != nil && t.subject.Hash != "" && t.subject.Hash != t.hash {
		if lines := richtext.QuoteLines(t.text, 2, 120); len(lines) > 0 {
			p.Quote = "> " + strings.Join(lines, "\n> ") + "\n\n"
		}
	}
	return p
}

func (w *world) snapshot() snapshot {
	sessionEnd := w.now.Add(-55 * time.Minute)
	marks := map[string]bool{}
	var bms []string
	for _, n := range bookmarked {
		marks[w.byName[n]] = true
		bms = append(bms, w.byName[n])
	}
	me := w.feeds[0]
	s := snapshot{
		GeneratedAt: w.now.UnixMilli(), SessionEnd: sessionEnd.UnixMilli(),
		Pod:  api.Pod{Name: "home", URL: podURL, Version: "0.1.0-mock"},
		User: api.User{ID: 1, Nick: "ada", IsAdmin: true, Feed: w.ref(me), InviteQuota: 3},
		Settings: api.Settings{Theme: "twtxter", Mode: "auto", ThreadView: "tree",
			MarkRead: "on-select", ShowDomain: "always", HoldSeconds: 150},
		FeedFollows: map[int64][]int64{}, Bookmarks: bms, HoldIn: 150,
		Previews: map[string]api.LinkPreview{},
	}
	for u, p := range previews {
		s.Previews[u] = api.LinkPreview{URL: u, Site: p[0], Title: p[1], Description: p[2]}
	}
	for _, t := range w.twts {
		s.Twts = append(s.Twts, w.dto(t, sessionEnd, marks))
	}
	held := w.dto(w.held, sessionEnd, marks)
	held.State.Held = &api.Held{}
	s.Held = &held

	followers := map[int64]int{}
	for _, f := range w.feeds {
		for _, fl := range f.meta.Follows() {
			if o := w.byURL[twtxt.NormalizeFeedURL(fl.URL)]; o != nil {
				s.FeedFollows[f.id] = append(s.FeedFollows[f.id], o.id)
				followers[o.id]++
			}
		}
	}
	for _, f := range w.feeds {
		var links []api.Link
		for _, l := range f.meta.Links() {
			links = append(links, api.Link{Title: l.Text, URL: l.URL, Verified: l.Text == "Garden"})
		}
		n := 0
		for _, t := range w.twts {
			if t.f == f && !t.archived {
				n++
			}
		}
		followsYou := false
		for _, id := range s.FeedFollows[f.id] {
			followsYou = followsYou || id == me.id
		}
		desc := f.meta.Get("description")
		feedDTO := api.Feed{
			FeedRef: w.ref(f), Description: desc, Links: links,
			Following: len(f.meta.Follows()), Followers: followers[f.id], Twts: n,
			Status: f.status, Error: f.errText, HasArchive: len(f.archive) > 0, FollowsYou: followsYou,
		}
		if f.status == "ok" && f.key != "me" && !strings.HasPrefix(f.url, podURL) {
			feedDTO.LastFetch = w.now.Add(-time.Duration(3+f.id%7) * time.Minute).UnixMilli()
		}
		s.Feeds = append(s.Feeds, feedDTO)
	}
	s.Suggestions = w.suggestions(me, sessionEnd, marks)
	return s
}

// suggestions are feeds the viewer's follows follow, ranked by how many.
func (w *world) suggestions(me *feed, sessionEnd time.Time, marks map[string]bool) []api.Suggestion {
	follows := map[string]bool{twtxt.NormalizeFeedURL(me.url): true}
	for _, fl := range me.meta.Follows() {
		follows[twtxt.NormalizeFeedURL(fl.URL)] = true
	}
	type cand struct {
		nick, url string
		by        []*feed
	}
	cands := map[string]*cand{}
	for _, fl := range me.meta.Follows() {
		f := w.byURL[twtxt.NormalizeFeedURL(fl.URL)]
		if f == nil {
			continue
		}
		for _, o := range f.meta.Follows() {
			key := twtxt.NormalizeFeedURL(o.URL)
			if follows[key] {
				continue
			}
			c := cands[key]
			if c == nil {
				c = &cand{nick: o.Nick, url: o.URL}
				cands[key] = c
			}
			c.by = append(c.by, f)
		}
	}
	var out []api.Suggestion
	for key, c := range cands {
		sg := api.Suggestion{Count: len(c.by)}
		if f := w.byURL[key]; f != nil {
			sg.Feed = w.ref(f)
			for _, t := range w.twts {
				if t.f == f && t.parent == "" {
					d := w.dto(t, sessionEnd, marks).Twt
					sg.Latest = &d
					break
				}
			}
		} else {
			sg.Feed = w.unknownRef(c.nick, c.url)
		}
		for i, f := range c.by {
			if i == 3 {
				break
			}
			sg.SharedBy = append(sg.SharedBy, w.ref(f))
		}
		out = append(out, sg)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Feed.Nick < out[j].Feed.Nick
	})
	return out
}
