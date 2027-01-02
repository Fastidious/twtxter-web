// Package view shapes what the store keeps into what a user sees: feeds
// told apart when they share a nick, twts as rich text with their reply
// counts, and the user's own marks on them.
package view

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"

	"git.mills.io/fastidious/twtxter/avatar"
	"git.mills.io/fastidious/twtxter/twtxt"

	"git.mills.io/fastidious/twtxter-web/internal/api"
	"git.mills.io/fastidious/twtxter-web/internal/richtext"
	"git.mills.io/fastidious/twtxter-web/internal/store"
)

// Presenter builds the API's shapes.
type Presenter struct {
	st *store.Store
	// Image returns the URL an image in a twt is shown from (the pod's
	// image proxy).
	Image func(src string) string
	// WantPreview asks for a link's preview the pod hasn't fetched yet,
	// or fetched long enough ago that Stale says it's time again.
	WantPreview func(url string)
	// Stale tells whether a link's preview, fetched at fetchedAt (Unix
	// milliseconds), should be fetched again. Nil: never.
	Stale func(url string, fetchedAt int64) bool
	// Links are a feed's links, with which of them are verified.
	Links func(ctx context.Context, f store.Feed) ([]api.Link, error)
	// Media is where the pod's uploads are, <public_url>/media/: images
	// there get their size.
	Media string
	// Host is the pod's own, its public URL's: a link to one of its
	// conversations (/t/<hash>) quotes that twt.
	Host string

	mu    sync.Mutex
	names *names
}

// New returns a Presenter.
func New(st *store.Store, image func(string) string) *Presenter {
	return &Presenter{st: st, Image: image}
}

// names is every feed's nick, to tell apart feeds that share one.
type names struct {
	byNick map[string][]store.FeedName // lower-cased nick
	byNorm map[string]store.FeedName
	byID   map[int64]store.FeedName
}

// nick is what a viewer calls a feed: the name they gave it when they
// follow it, else its own nick, else its host. own is the feed's own nick
// when that's another.
func (n *names) nick(v Viewer, id int64, feedNick, url string) (nick, own string) {
	nick = v.calls(id)
	switch {
	case nick == "" && feedNick == "":
		return HostOf(url), ""
	case nick == "":
		return feedNick, ""
	case nick == feedNick:
		return nick, ""
	}
	return nick, feedNick
}

// others are the feeds, but for one, that a viewer sees under a nick.
func (n *names) others(v Viewer, id int64, nick string) []store.FeedName {
	key := strings.ToLower(nick)
	var out []store.FeedName
	for _, f := range n.byNick[key] {
		if f.ID != id && v.calls(f.ID) == "" {
			out = append(out, f)
		}
	}
	for _, o := range v.called[key] {
		if f, ok := n.byID[o]; ok && o != id {
			out = append(out, f)
		}
	}
	return out
}

// Invalidate forgets the nicks, after a feed's changed.
func (p *Presenter) Invalidate() {
	p.mu.Lock()
	p.names = nil
	p.mu.Unlock()
}

func (p *Presenter) loadNames(ctx context.Context) (*names, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.names != nil {
		return p.names, nil
	}
	all, err := p.st.FeedNames(ctx)
	if err != nil {
		return nil, err
	}
	n := &names{byNick: map[string][]store.FeedName{}, byNorm: map[string]store.FeedName{}, byID: make(map[int64]store.FeedName, len(all))}
	for _, f := range all {
		nick := f.Nick
		if nick == "" {
			nick = HostOf(f.URL)
		}
		n.byID[f.ID] = f
		n.byNick[strings.ToLower(nick)] = append(n.byNick[strings.ToLower(nick)], f)
		n.byNorm[twtxt.NormalizeFeedURL(f.URL)] = f
	}
	// A feed's other addresses, as a copy merged into it had, name it too.
	aliases, err := p.st.AliasNorms(ctx)
	if err != nil {
		return nil, err
	}
	for norm, id := range aliases {
		if _, ok := n.byNorm[norm]; !ok {
			if f, ok := n.byID[id]; ok {
				n.byNorm[norm] = f
			}
		}
	}
	p.names = n
	return n, nil
}

// Viewer is who's looking.
type Viewer struct {
	UserID   int64
	Own      store.Feed
	Subs     map[int64]store.Sub
	Muted    map[int64]bool
	HideBots bool
	Filters  []Filter

	called map[string][]int64 // the feeds they named, by that name in lower case
}

// calls is the name the viewer gave a feed they follow, "" if none.
func (v Viewer) calls(id int64) string {
	if s := v.Subs[id]; s.Kind == "follow" {
		return s.Nick
	}
	return ""
}

// Viewer gathers what shaping things for a user needs.
func (p *Presenter) Viewer(ctx context.Context, userID int64, hideBots bool) (Viewer, error) {
	v := Viewer{UserID: userID, HideBots: hideBots}
	if userID == 0 {
		// Anyone, signed out, on a public page: nothing of their own.
		return v, nil
	}
	var err error
	if v.Own, err = p.st.LocalFeed(ctx, userID); err != nil {
		return v, err
	}
	if v.Subs, err = p.st.Subscriptions(ctx, userID); err != nil {
		return v, err
	}
	v.called = map[string][]int64{}
	for id := range v.Subs {
		if nick := strings.ToLower(v.calls(id)); nick != "" {
			v.called[nick] = append(v.called[nick], id)
		}
	}
	if v.Muted, err = p.st.MutedIDs(ctx, userID); err != nil {
		return v, err
	}
	v.Filters, err = LoadFilters(ctx, p.st, userID)
	return v, err
}

// HostOf is a URL's host without "www.", how twtxter names a feed with no
// nick and tells feeds apart.
func HostOf(u string) string {
	if i := strings.Index(u, "://"); i >= 0 {
		u = u[i+3:]
	}
	if i := strings.IndexAny(u, "/:?#"); i >= 0 {
		u = u[:i]
	}
	return strings.TrimPrefix(strings.ToLower(u), "www.")
}

// handle is twtxter's: the domain, or host/path when another feed with the
// same nick, one of others, lives on the same domain.
func handle(url string, others []store.FeedName) string {
	d := HostOf(url)
	for _, o := range others {
		if HostOf(o.URL) == d {
			s := url
			if i := strings.Index(s, "://"); i >= 0 {
				s = s[i+3:]
			}
			return strings.TrimSuffix(s, "/twtxt.txt")
		}
	}
	return d
}

// Ref describes a feed.
func (p *Presenter) Ref(ctx context.Context, v Viewer, f store.Feed) (api.FeedRef, error) {
	n, err := p.loadNames(ctx)
	if err != nil {
		return api.FeedRef{}, err
	}
	return p.ref(n, v, f), nil
}

func (p *Presenter) ref(n *names, v Viewer, f store.Feed) api.FeedRef {
	nick, own := n.nick(v, f.ID, f.Nick, f.URL)
	others := n.others(v, f.ID, nick)
	r := api.FeedRef{
		ID: f.ID, URL: f.URL, Nick: nick, OwnNick: own, Handle: handle(f.URL, others), Ambiguous: len(others) > 0,
		ColorSeed: avatar.Seed(f.URL), Sub: v.Subs[f.ID].Kind,
		Local: f.LocalUserID != 0, Bot: f.Bot(), Muted: v.Muted[f.ID],
	}
	if f.Avatar != "" {
		r.Avatar = AvatarPath(f)
	}
	return r
}

// AvatarPath is where a feed's avatar is shown from, on the pod. The
// avatar's URL is in the query, hashed: a new avatar is a new URL, so
// browsers don't keep showing the old one.
func AvatarPath(f store.Feed) string {
	sum := sha256.Sum256([]byte(f.Avatar))
	return "/av/" + strconv.FormatInt(f.ID, 10) + "?v=" + hex.EncodeToString(sum[:4])
}

// mentionRef describes a mentioned feed, known to the pod or not.
func (p *Presenter) mentionRef(n *names, v Viewer, m twtxt.Mention, feeds map[int64]store.Feed) api.FeedRef {
	if fn, ok := n.byNorm[twtxt.NormalizeFeedURL(m.URL)]; ok && m.URL != "" {
		if f, ok := feeds[fn.ID]; ok {
			return p.ref(n, v, f)
		}
		nick, own := n.nick(v, fn.ID, fn.Nick, fn.URL)
		others := n.others(v, fn.ID, nick)
		return api.FeedRef{ID: fn.ID, URL: fn.URL, Nick: nick, OwnNick: own, Handle: handle(fn.URL, others),
			Ambiguous: len(others) > 0, ColorSeed: avatar.Seed(fn.URL), Sub: v.Subs[fn.ID].Kind, Local: fn.Local, Muted: v.Muted[fn.ID]}
	}
	nick := m.Nick
	if nick == "" {
		nick = HostOf(m.URL)
	}
	return api.FeedRef{URL: m.URL, Nick: nick, Handle: HostOf(m.URL), ColorSeed: avatar.Seed(m.URL)}
}

// resolver resolves a twt's mentions and images for richtext.
type resolver struct {
	p     *Presenter
	n     *names
	v     Viewer
	feeds map[int64]store.Feed
}

func (r resolver) Mention(m twtxt.Mention) api.Inline {
	if m.URL == "" {
		return api.Inline{T: "mention", Nick: m.Nick}
	}
	ref := r.p.mentionRef(r.n, r.v, m, r.feeds)
	return api.Inline{T: "mention", Nick: ref.Nick, URL: ref.URL, FeedID: ref.ID, Handle: ref.Handle, Ambiguous: ref.Ambiguous}
}

func (r resolver) Image(src string) string {
	if r.p.Image == nil {
		return src
	}
	return r.p.Image(src)
}

func (r resolver) nickFor(m twtxt.Mention) string { return r.Mention(m).Nick }

// Twts shapes twts for a viewer, with their cards.
func (p *Presenter) Twts(ctx context.Context, v Viewer, ts []store.Twt) ([]api.Twt, error) {
	return p.twts(ctx, v, ts, true)
}

func (p *Presenter) twts(ctx context.Context, v Viewer, ts []store.Twt, withEmbeds bool) ([]api.Twt, error) {
	out := make([]api.Twt, 0, len(ts))
	if len(ts) == 0 {
		return out, nil
	}
	n, err := p.loadNames(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(ts))
	feedIDs := map[int64]bool{}
	hashes := make([]string, 0, len(ts))
	for _, t := range ts {
		ids = append(ids, t.ID)
		hashes = append(hashes, t.Hash)
		feedIDs[t.FeedID] = true
	}
	fids := make([]int64, 0, len(feedIDs))
	for id := range feedIDs {
		fids = append(fids, id)
	}
	feeds, err := p.st.FeedsByID(ctx, fids)
	if err != nil {
		return nil, err
	}
	marks, err := p.st.MarksOf(ctx, v.UserID, ids)
	if err != nil {
		return nil, err
	}
	replies, err := p.st.ReplyCounts(ctx, hashes)
	if err != nil {
		return nil, err
	}
	r := resolver{p: p, n: n, v: v, feeds: feeds}
	var held *api.Held
	for _, t := range ts {
		if t.Held && held == nil {
			until, err := p.st.HoldUntil(ctx, v.UserID)
			if err != nil {
				return nil, err
			}
			held = &api.Held{ReleaseAt: until.UnixMilli()}
		}
	}
	for _, t := range ts {
		f := feeds[t.FeedID]
		own := f.LocalUserID != 0 && f.LocalUserID == v.UserID
		tw := api.Twt{
			Hash: t.Hash, HashVersion: t.HashVersion, Feed: p.ref(n, v, f),
			CreatedAt: t.Created, TsRaw: t.TsRaw, Root: t.Root, Parent: t.Parent,
			Body:       richtext.Body(t.Text, r),
			Snippet:    richtext.Snippet(t.Text, r.nickFor),
			Raw:        t.Text,
			ReplyCount: replies[t.Hash],
			State: api.TwtState{
				// Signed out, nothing is news: there's no one to mark it read.
				Read: own || marks.Read[t.ID] || v.UserID == 0, Bookmarked: marks.Bookmarked[t.ID],
				Dim: v.dim(t), Own: own, Present: t.Present, Archived: t.Archived,
			},
		}
		if t.Held && own {
			tw.State.Held = held
		}
		if s := twtxt.SubjectOf(t.Text); s != nil && s.Hash != "" {
			tw.Subject = &api.Subject{Hash: s.Hash}
		}
		prefix, _ := richtext.Addressing(t.Text)
		for _, m := range twtxt.MentionsOf(prefix) {
			tw.To = append(tw.To, p.mentionRef(n, v, m, feeds))
		}
		out = append(out, tw)
	}
	if err := p.imageSizes(ctx, out); err != nil {
		return nil, err
	}
	if withEmbeds {
		if err := p.embeds(ctx, v, ts, out); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// imageSizes gives the pod's own uploads in twts their width and height.
func (p *Presenter) imageSizes(ctx context.Context, ts []api.Twt) error {
	if p.Media == "" {
		return nil
	}
	upload := func(in *api.Inline) string {
		if in.T != "img" || !strings.HasPrefix(in.Orig, p.Media) {
			return ""
		}
		id, _, _ := strings.Cut(strings.TrimPrefix(in.Orig, p.Media), ".")
		return id
	}
	var ids []string
	for i := range ts {
		eachInline(ts[i].Body, func(in *api.Inline) {
			if id := upload(in); id != "" {
				ids = append(ids, id)
			}
		})
	}
	if len(ids) == 0 {
		return nil
	}
	sizes, err := p.st.UploadSizes(ctx, ids)
	if err != nil {
		return err
	}
	for i := range ts {
		eachInline(ts[i].Body, func(in *api.Inline) {
			if wh, ok := sizes[upload(in)]; ok {
				in.Width, in.Height = wh[0], wh[1]
			}
		})
	}
	return nil
}

// eachInline calls fn on every inline in blocks, nested ones too.
func eachInline(blocks []api.Block, fn func(*api.Inline)) {
	for i := range blocks {
		b := &blocks[i]
		for j := range b.C {
			fn(&b.C[j])
		}
		for _, item := range b.Items {
			for j := range item {
				fn(&item[j])
			}
		}
		eachInline(b.B, fn)
	}
}

// Twt shapes one twt.
func (p *Presenter) Twt(ctx context.Context, v Viewer, t store.Twt) (api.Twt, error) {
	out, err := p.Twts(ctx, v, []store.Twt{t})
	if err != nil {
		return api.Twt{}, err
	}
	return out[0], nil
}

// Prefill is what the composer starts a reply with: twtxter's ReplyText
// and ReplyQuote. A reply continues the conversation's subject; a branch
// starts one at this twt.
func (p *Presenter) Prefill(ctx context.Context, v Viewer, t store.Twt, branch bool) (api.ReplyPrefill, error) {
	f, err := p.st.FeedByID(ctx, t.FeedID)
	if err != nil {
		return api.ReplyPrefill{}, err
	}
	n, err := p.loadNames(ctx)
	if err != nil {
		return api.ReplyPrefill{}, err
	}
	out := api.ReplyPrefill{Prefix: ReplySubject(t, branch) + " "}
	if f.LocalUserID != v.UserID {
		out.Prefix += "@<" + p.ref(n, v, f).Nick + " " + f.URL + "> "
	}
	if !branch && t.Parent != "" && t.Parent != t.Hash {
		if lines := richtext.QuoteLines(t.Text, 2, 120); len(lines) > 0 {
			out.Quote = "> " + strings.Join(lines, "\n> ") + "\n\n"
		}
	}
	return out, nil
}

// ReplySubject is the "(#hash)" a reply to t starts with: a reply
// continues the conversation's subject; a branch starts one at t. The twt
// may be gone, deleted or edited while its reply was written: the reply
// still joins the conversation.
func ReplySubject(t store.Twt, branch bool) string {
	if !branch && t.Parent != "" {
		return "(#" + t.Parent + ")"
	}
	return "(#" + t.Hash + ")"
}

// Feed describes a feed in full, as its page shows it.
func (p *Presenter) Feed(ctx context.Context, v Viewer, f store.Feed) (api.Feed, error) {
	n, err := p.loadNames(ctx)
	if err != nil {
		return api.Feed{}, err
	}
	st, err := p.st.StatsOf(ctx, f, v.UserID)
	if err != nil {
		return api.Feed{}, err
	}
	out := api.Feed{
		FeedRef: p.ref(n, v, f), Description: richtext.SmartPlain(f.Description),
		Following: f.Following, Followers: st.Followers, Twts: st.Twts,
		Status: f.Status, Error: f.Error, LastFetch: f.LastFetch,
		HasArchive: f.Prev != "", FollowsYou: st.FollowsYou,
	}
	if out.Status == "new" {
		out.Status = "ok"
	}
	if f.Redirect != "" && out.Error == "" {
		out.Error = "Moved permanently to " + f.Redirect
	}
	if p.Links != nil {
		if out.Links, err = p.Links(ctx, f); err != nil {
			return api.Feed{}, err
		}
	}
	return out, nil
}

// Unknown describes a feed the pod knows only by its URL, such as one
// suggested by a "# follow" line.
func (p *Presenter) Unknown(nick, url string) api.FeedRef {
	if nick == "" {
		nick = HostOf(url)
	}
	return api.FeedRef{URL: url, Nick: nick, Handle: HostOf(url), ColorSeed: avatar.Seed(url)}
}

// Nicks suggests feeds whose nick, their own or the viewer's for them,
// starts with q, for an @mention being typed: those the viewer follows
// first.
func (p *Presenter) Nicks(ctx context.Context, v Viewer, q string, limit int) ([]api.FeedRef, error) {
	out := []api.FeedRef{}
	q = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(q), "@"))
	n, err := p.loadNames(ctx)
	if err != nil {
		return nil, err
	}
	var followed, others []int64
	nickOf := map[int64]string{} // those found, as the viewer calls them
	add := func(f store.FeedName) {
		if _, ok := nickOf[f.ID]; ok {
			return
		}
		nick, _ := n.nick(v, f.ID, f.Nick, f.URL)
		nickOf[f.ID] = strings.ToLower(nick)
		if v.Subs[f.ID].Kind != "" {
			followed = append(followed, f.ID)
		} else {
			others = append(others, f.ID)
		}
	}
	for nick, fs := range n.byNick {
		if strings.HasPrefix(nick, q) {
			for _, f := range fs {
				add(f)
			}
		}
	}
	for nick, ids := range v.called {
		if strings.HasPrefix(nick, q) {
			for _, id := range ids {
				if f, ok := n.byID[id]; ok {
					add(f)
				}
			}
		}
	}
	byNick := func(ids []int64) {
		sort.Slice(ids, func(i, j int) bool {
			a, b := nickOf[ids[i]], nickOf[ids[j]]
			return a < b || (a == b && ids[i] < ids[j])
		})
	}
	byNick(followed)
	byNick(others)
	ids := append(followed, others...)
	if len(ids) > limit {
		ids = ids[:limit]
	}
	feeds, err := p.st.FeedsByID(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		out = append(out, p.ref(n, v, feeds[id]))
	}
	return out, nil
}

var plainMention = regexp.MustCompile(`(^|[\s(])@([A-Za-z0-9_][A-Za-z0-9_.-]*)\b([^@<]|$)`)

// ExpandMentions turns @nick into @<nick url>, as twtxter's composer does:
// for the nicks the author picked from autocomplete, then for feeds they
// follow (and their own) whose nick, or the author's name for them, no
// other feed shares.
func (p *Presenter) ExpandMentions(ctx context.Context, v Viewer, text string, picked map[string]string) (string, error) {
	n, err := p.loadNames(ctx)
	if err != nil {
		return "", err
	}
	known := map[string]string{}
	for nick, fs := range n.byNick {
		if len(fs) != 1 || slices.ContainsFunc(v.called[nick], func(id int64) bool { return id != fs[0].ID }) {
			continue // ambiguous: only expanded when picked
		}
		if f := fs[0]; f.ID == v.Own.ID || v.Subs[f.ID].Kind == "follow" {
			known[nick] = f.URL
		}
	}
	for nick, ids := range v.called {
		if f, ok := n.byID[ids[0]]; ok && len(n.others(v, f.ID, nick)) == 0 {
			known[nick] = f.URL
		}
	}
	for nick, u := range picked {
		if u = strings.TrimSpace(u); u != "" && !strings.ContainsAny(u, " <>") {
			known[strings.ToLower(nick)] = u
		}
	}
	expand := func(s string) string {
		return plainMention.ReplaceAllStringFunc(s, func(m string) string {
			sub := plainMention.FindStringSubmatch(m)
			u, ok := known[strings.ToLower(sub[2])]
			if !ok {
				return m
			}
			return sub[1] + "@<" + sub[2] + " " + u + ">" + sub[3]
		})
	}
	// Twice: a match takes the character after it, which may be where the
	// next mention starts ("@a @b").
	return expand(expand(text)), nil
}
