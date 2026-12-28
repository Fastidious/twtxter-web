package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"sync"
	"time"

	"git.mills.io/fastidious/twtxter-web/internal/api"
	"git.mills.io/fastidious/twtxter-web/internal/store"
	"git.mills.io/fastidious/twtxter-web/internal/view"
	"git.mills.io/fastidious/twtxter/search"
)

// Those readable are for anyone too when the pod is open to readers
// (open.go): the pod's own list, any conversation and twt by its link,
// and its people's feeds.
func (s *Server) reads(mux *http.ServeMux) {
	for _, v := range []string{"timeline", "unread", "mentions", "bookmarks"} {
		mux.HandleFunc("GET /api/"+v, s.forApps(s.authed(s.list(v))))
	}
	mux.HandleFunc("GET /api/pod", s.forApps(s.readable(s.list("pod"))))
	mux.HandleFunc("GET /api/conversations", s.forApps(s.authed(s.conversations("timeline"))))
	mux.HandleFunc("GET /api/search", s.forApps(s.authed(s.search)))
	mux.HandleFunc("GET /api/counts", s.forApps(s.authed(s.counts)))
	mux.HandleFunc("GET /api/twts/{hash}", s.forApps(s.readable(s.twt)))
	mux.HandleFunc("GET /api/twts/{hash}/reply", s.authed(s.replyPrefill))
	mux.HandleFunc("GET /api/threads/{hash}", s.forApps(s.readable(s.thread)))
	mux.HandleFunc("GET /api/feeds/{id}", s.forApps(s.readable(s.feed)))
	mux.HandleFunc("GET /api/feeds/{id}/twts", s.forApps(s.readable(s.feedTwts)))
	mux.HandleFunc("GET /api/feeds/{id}/card", s.readable(s.card))
	mux.HandleFunc("GET /api/following", s.forApps(s.authed(s.following)))
	mux.HandleFunc("GET /api/followers", s.authed(s.listFollowers))
	mux.HandleFunc("POST /api/followers/seen", s.authed(s.followersSeen))
	mux.HandleFunc("GET /api/discover", s.forApps(s.authed(s.discover)))
	mux.HandleFunc("GET /api/nicks", s.authed(s.nicks))
	mux.HandleFunc("GET /api/events", s.forApps(s.authed(s.events)))
}

// who is the viewer, as the presenter needs them: anyone, signed out,
// on a readable route.
func (s *Server) who(r *http.Request) (view.Viewer, error) {
	u := viewer(r)
	if u == nil {
		return s.anyone(r.Context())
	}
	if _, err := s.ownFeed(r.Context(), *u); err != nil {
		return view.Viewer{}, err
	}
	set, err := s.settings(r, u.ID)
	if err != nil {
		return view.Viewer{}, err
	}
	return s.view.Viewer(r.Context(), u.ID, set.HideBots)
}

func (s *Server) cursor(w http.ResponseWriter, r *http.Request) (store.Cursor, bool) {
	c, err := store.ParseCursor(r.URL.Query().Get("before"))
	if err != nil {
		s.problem(w, http.StatusBadRequest, "bad_cursor", "Bad page cursor", "")
		return c, false
	}
	return c, true
}

// page answers with a page of twts, and on the timeline's first page the
// divider.
func (s *Server) page(w http.ResponseWriter, r *http.Request, v view.Viewer, l store.List) {
	ctx := r.Context()
	read := s.listPage
	if l.Archived {
		read = s.archivePage
	}
	ts, next, err := read(ctx, v, l)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	items, err := s.view.Twts(ctx, v, ts)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := api.Page[api.Twt]{Items: items, Next: next}
	if l.View == "timeline" && l.Before.Key == "" {
		if out.Divider, err = s.divider(ctx, v, l); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	s.json(w, http.StatusOK, out)
}

func (s *Server) list(name string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if (name == "timeline" || name == "pod") && r.URL.Query().Get("view") == "grouped" {
			s.conversations(name)(w, r)
			return
		}
		v, err := s.who(r)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		c, ok := s.cursor(w, r)
		if !ok {
			return
		}
		s.page(w, r, v, store.List{UserID: v.UserID, View: name, HideBots: v.HideBots, Before: c})
	}
}

// conversations is a list grouped, the timeline or the pod's: each
// conversation it takes part in, with where it started and its latest
// reply.
func (s *Server) conversations(list string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { s.grouped(w, r, list) }
}

func (s *Server) grouped(w http.ResponseWriter, r *http.Request, list string) {
	v, err := s.who(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	c, ok := s.cursor(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	convs, next, err := s.st.Conversations(ctx, store.List{UserID: v.UserID, View: list, HideBots: v.HideBots, Before: c})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	type group struct {
		root, latest *store.Twt
		all          []store.Twt
	}
	groups := make([]group, len(convs))
	var shown []store.Twt
	var ids, feedIDs []int64
	for i, cv := range convs {
		all, err := s.st.Thread(ctx, cv.Root, v.UserID)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		g := group{all: all}
		for j := range all {
			t := &all[j]
			ids = append(ids, t.ID)
			feedIDs = append(feedIDs, t.FeedID)
			if t.Hash == cv.Root {
				g.root = t
			} else if g.latest == nil || t.Created >= g.latest.Created {
				g.latest = t
			}
		}
		for _, t := range []*store.Twt{g.root, g.latest} {
			if t != nil {
				shown = append(shown, *t)
			}
		}
		groups[i] = g
	}
	presented, err := s.view.Twts(ctx, v, shown)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	byHash := map[string]*api.Twt{}
	for i := range presented {
		byHash[presented[i].Hash] = &presented[i]
	}
	marks, err := s.st.MarksOf(ctx, v.UserID, ids)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	feeds, err := s.st.FeedsByID(ctx, feedIDs)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	items := make([]api.Conversation, 0, len(convs))
	for i, cv := range convs {
		g := groups[i]
		out := api.Conversation{RootHash: cv.Root, ActiveAt: cv.ActiveAt, Participants: []api.FeedRef{}}
		if g.root != nil {
			out.Root = byHash[g.root.Hash]
		}
		if g.latest != nil {
			out.Latest = byHash[g.latest.Hash]
		}
		seen := map[int64]bool{}
		for j := len(g.all) - 1; j >= 0; j-- {
			t := g.all[j]
			if t.Hash != cv.Root {
				out.Replies++
			}
			if f := feeds[t.FeedID]; v.UserID != 0 && !marks.Read[t.ID] && f.LocalUserID != v.UserID {
				out.Unread++
			}
			if !seen[t.FeedID] && len(out.Participants) < 6 {
				seen[t.FeedID] = true
				ref, err := s.view.Ref(ctx, v, feeds[t.FeedID])
				if err != nil {
					s.fail(w, r, err)
					return
				}
				out.Participants = append(out.Participants, ref)
			}
		}
		items = append(items, out)
	}
	s.json(w, http.StatusOK, api.Page[api.Conversation]{Items: items, Next: next})
}

// search finds twts by words, #tags, from:nick and dates, as twtxter's
// search package reads them. The dates are days in the time zone tz
// names (UTC without one), and order=dmy reads 03-04-2025 as 3 April, as
// the client's locale writes dates. The first page counts all it finds.
func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	v, err := s.who(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	c, ok := s.cursor(w, r)
	if !ok {
		return
	}
	in := r.URL.Query()
	loc := time.UTC
	if tz := in.Get("tz"); tz != "" {
		if l, err := time.LoadLocation(tz); err == nil {
			loc = l
		}
	}
	q := search.Parse(in.Get("q"), search.Options{Loc: loc, DayFirst: in.Get("order") == "dmy", Now: s.now()})
	out := api.Search{Items: []api.Twt{}, Match: q.Match, Dates: q.Dates}
	if q.Empty() {
		s.json(w, http.StatusOK, out)
		return
	}
	l := store.List{UserID: v.UserID, View: "search", HideBots: v.HideBots, Limit: 50, Before: c,
		Text: q.Words, From: q.From, Tags: q.Tags}
	if !q.Since.IsZero() {
		l.Since = q.Since.UnixMilli()
	}
	if !q.Until.IsZero() {
		// 0 would leave it open: one ending by 1970, or before it
		// starts, finds nothing.
		if l.Until = q.Until.UnixMilli(); l.Until <= l.Since {
			l.Until = -1
		}
	}
	// The count reads all the search finds: it runs beside the page, not
	// after it.
	var wg sync.WaitGroup
	var countErr error
	if c.Key == "" {
		var keep func(store.Twt) bool
		if len(v.Filters) > 0 {
			keep = func(t store.Twt) bool { return !v.Hidden(t) }
		}
		wg.Go(func() {
			var n int
			n, countErr = s.st.Count(r.Context(), l, keep)
			out.Total = &n
		})
	}
	ts, next, err := s.listPage(r.Context(), v, l)
	wg.Wait()
	if err == nil {
		err = countErr
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if out.Items, err = s.view.Twts(r.Context(), v, ts); err != nil {
		s.fail(w, r, err)
		return
	}
	out.Next = next
	s.json(w, http.StatusOK, out)
}

// unreadCounts are how many unread twts each view has for a person.
func (s *Server) unreadCounts(ctx context.Context, userID int64, hideBots bool) (api.Counts, error) {
	var c api.Counts
	for view, dst := range map[string]*int{"timeline": &c.Timeline, "unread": &c.Unread, "mentions": &c.Mentions, "pod": &c.Pod} {
		n, err := s.st.Unread(ctx, store.List{UserID: userID, View: view, HideBots: hideBots})
		if err != nil {
			return c, err
		}
		*dst = n
	}
	return c, nil
}

func (s *Server) countsFor(r *http.Request, userID int64, hideBots bool) (api.Counts, error) {
	c, err := s.unreadCounts(r.Context(), userID, hideBots)
	if err != nil {
		return c, err
	}
	if u := viewer(r); u != nil && u.IsAdmin {
		n, err := s.st.CountPendingCerts(r.Context())
		if err != nil {
			return c, err
		}
		c.Admin = n
	}
	return c, nil
}

func (s *Server) counts(w http.ResponseWriter, r *http.Request) {
	v, err := s.who(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	c, err := s.countsFor(r, v.UserID, v.HideBots)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.json(w, http.StatusOK, c)
}

func (s *Server) twtOr404(w http.ResponseWriter, r *http.Request, hash string) (store.Twt, bool) {
	t, err := s.st.TwtByHash(r.Context(), hash)
	if err == nil && t.Held {
		// A held twt is its author's alone until it goes out.
		f, ferr := s.st.FeedByID(r.Context(), t.FeedID)
		if u := viewer(r); ferr != nil || u == nil || f.LocalUserID != u.ID {
			err = store.ErrNotFound
		}
	}
	if err == nil {
		var ok bool
		if ok, err = s.anyoneMayReadTwt(r, t); err == nil && !ok {
			err = store.ErrNotFound
		}
	}
	if errors.Is(err, store.ErrNotFound) {
		s.problem(w, http.StatusNotFound, "not_found", "No such twt", "The pod hasn't seen a twt with that hash.")
		return t, false
	}
	if err != nil {
		s.fail(w, r, err)
		return t, false
	}
	return t, true
}

func (s *Server) twt(w http.ResponseWriter, r *http.Request) {
	v, err := s.who(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	t, ok := s.twtOr404(w, r, r.PathValue("hash"))
	if !ok {
		return
	}
	if !t.Present {
		s.problem(w, http.StatusNotFound, "not_found", "No such twt", "It's gone from its feed, deleted or edited.")
		return
	}
	out, err := s.view.Twt(r.Context(), v, t)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.json(w, http.StatusOK, out)
}

func (s *Server) replyPrefill(w http.ResponseWriter, r *http.Request) {
	v, err := s.who(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	t, ok := s.twtOr404(w, r, r.PathValue("hash"))
	if !ok {
		return
	}
	out, err := s.view.Prefill(r.Context(), v, t, r.URL.Query().Get("branch") == "1")
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.json(w, http.StatusOK, out)
}

// thread is a conversation as a tree: depth first from where it starts,
// each twt's replies oldest first. A start the pod hasn't seen is a node
// without a twt.
func (s *Server) thread(w http.ResponseWriter, r *http.Request) {
	v, err := s.who(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	ctx := r.Context()
	asked := r.PathValue("hash")
	root, known := asked, true
	if t, err := s.st.TwtByHash(ctx, asked); err == nil {
		root = t.Root
	} else if errors.Is(err, store.ErrNotFound) {
		known = false
	} else {
		s.fail(w, r, err)
		return
	}
	ts, err := s.st.Thread(ctx, root, v.UserID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	// Signed out, the twt asked for has to be one a reader may see (the
	// store leaves out the rest); a start the pod hasn't seen opens only
	// for replies they may.
	if viewer(r) == nil && !slices.ContainsFunc(ts, func(t store.Twt) bool { return t.Hash == asked }) && (known || len(ts) == 0) {
		s.problem(w, http.StatusNotFound, "not_found", "No such conversation", "")
		return
	}
	presented, err := s.view.Twts(ctx, v, ts)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	// What the viewer's filters hide goes, with the replies under it, as
	// in twtxter; but never the way to the twt asked for.
	keep := map[string]bool{}
	byHashT := map[string]store.Twt{}
	for _, t := range ts {
		byHashT[t.Hash] = t
	}
	for h, seen := r.PathValue("hash"), 0; h != "" && seen < len(ts)+1; seen++ {
		keep[h] = true
		h = byHashT[h].Parent
	}
	hidden := map[string]bool{}
	for _, t := range ts {
		if t.Hash != root && !keep[t.Hash] && v.Hidden(t) {
			hidden[t.Hash] = true
		}
	}
	byHash := map[string]*api.Twt{}
	kids := map[string][]string{}
	for i, t := range ts {
		if _, dup := byHash[t.Hash]; dup || hidden[t.Hash] {
			continue
		}
		byHash[t.Hash] = &presented[i]
		if t.Hash != root {
			parent := t.Parent
			if parent == "" {
				parent = root
			}
			kids[parent] = append(kids[parent], t.Hash)
		}
	}
	out := api.Thread{Root: root, Nodes: []api.ThreadNode{}}
	seen := map[string]bool{}
	var walk func(h, parent string, depth int)
	walk = func(h, parent string, depth int) {
		seen[h] = true
		out.Nodes = append(out.Nodes, api.ThreadNode{Hash: h, Parent: parent, Depth: depth, Twt: byHash[h]})
		for _, k := range kids[h] {
			if !seen[k] {
				walk(k, h, depth+1)
			}
		}
	}
	walk(root, "", 0)
	// Replies to twts the pod no longer shows still belong here; not those
	// under a hidden one.
	under := func(t store.Twt) bool {
		for h, n := t.Parent, 0; h != "" && n <= len(ts); n++ {
			if hidden[h] {
				return true
			}
			h = byHashT[h].Parent
		}
		return false
	}
	for _, t := range ts {
		if !seen[t.Hash] && !hidden[t.Hash] && !under(t) {
			walk(t.Hash, root, 1)
		}
	}
	if out.Muted, err = s.st.ThreadMuted(ctx, v.UserID, root); err != nil {
		s.fail(w, r, err)
		return
	}
	for _, n := range out.Nodes {
		if n.Twt != nil {
			out.Size++
		}
		if n.Depth > 1 {
			out.Forked = true
		}
	}
	s.json(w, http.StatusOK, out)
}

func (s *Server) feedOr404(w http.ResponseWriter, r *http.Request) (store.Feed, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		s.problem(w, http.StatusNotFound, "not_found", "No such feed", "")
		return store.Feed{}, false
	}
	f, err := s.st.FeedByID(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		s.problem(w, http.StatusNotFound, "not_found", "No such feed", "")
		return f, false
	}
	if err != nil {
		s.fail(w, r, err)
		return f, false
	}
	return f, true
}

// readableFeed is feedOr404 for what a signed-out reader may see too.
func (s *Server) readableFeed(w http.ResponseWriter, r *http.Request) (store.Feed, bool) {
	f, ok := s.feedOr404(w, r)
	if !ok {
		return f, false
	}
	if ok, err := s.anyoneMaySee(r, f); err != nil {
		s.fail(w, r, err)
		return f, false
	} else if !ok {
		s.problem(w, http.StatusNotFound, "not_found", "No such feed", "")
		return f, false
	}
	return f, true
}

func (s *Server) feed(w http.ResponseWriter, r *http.Request) {
	v, err := s.who(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	f, ok := s.readableFeed(w, r)
	if !ok {
		return
	}
	out, err := s.view.Feed(r.Context(), v, f)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if viewer(r) != nil {
		out.Cert = s.certReview(r.Context(), f)
	}
	s.json(w, http.StatusOK, out)
}

func (s *Server) feedTwts(w http.ResponseWriter, r *http.Request) {
	v, err := s.who(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	f, ok := s.readableFeed(w, r)
	if !ok {
		return
	}
	c, ok := s.cursor(w, r)
	if !ok {
		return
	}
	s.page(w, r, v, store.List{UserID: v.UserID, View: "feed", FeedID: f.ID, Before: c, Archived: r.URL.Query().Get("archive") == "1"})
}

func (s *Server) card(w http.ResponseWriter, r *http.Request) {
	v, err := s.who(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	f, ok := s.readableFeed(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	out := api.Card{}
	if out.Feed, err = s.view.Feed(ctx, v, f); err != nil {
		s.fail(w, r, err)
		return
	}
	if t, err := s.st.LatestTwt(ctx, f.ID); err == nil {
		lt, err := s.view.Twt(ctx, v, t)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		out.Latest = &lt
	} else if !errors.Is(err, store.ErrNotFound) {
		s.fail(w, r, err)
		return
	}
	s.json(w, http.StatusOK, out)
}

func (s *Server) following(w http.ResponseWriter, r *http.Request) {
	v, err := s.who(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	ctx := r.Context()
	fl, err := s.st.Following(ctx, v.UserID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	items := make([]api.FollowItem, 0, len(fl))
	for _, fd := range fl {
		ref, err := s.view.Ref(ctx, v, fd.Feed)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		it := api.FollowItem{Feed: ref, Status: fd.Feed.Status, Unread: fd.Unread, LastTwtAt: fd.LastTwtAt}
		if it.Status == "new" {
			it.Status = "ok"
		}
		if fd.Feed.Redirect != "" {
			it.Attention = "redirect"
		}
		items = append(items, it)
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].LastTwtAt > items[j].LastTwtAt })
	s.json(w, http.StatusOK, items)
}

// discover suggests feeds the viewer's follows follow.
func (s *Server) discover(w http.ResponseWriter, r *http.Request) {
	v, err := s.who(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	ctx := r.Context()
	sgs, err := s.st.Suggestions(ctx, v.UserID, 20)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.peekSuggestions(v.UserID, sgs)
	var by []int64
	for _, sg := range sgs {
		by = append(by, sg.By...)
	}
	feeds, err := s.st.FeedsByID(ctx, by)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	items := make([]api.Suggestion, 0, len(sgs))
	for _, sg := range sgs {
		it := api.Suggestion{Count: len(sg.By), SharedBy: []api.FeedRef{}}
		f, err := s.st.FeedByNorm(ctx, sg.Norm)
		switch {
		case err == nil:
			if it.Feed, err = s.view.Ref(ctx, v, f); err != nil {
				s.fail(w, r, err)
				return
			}
			if t, err := s.st.LatestTwt(ctx, f.ID); err == nil {
				lt, err := s.view.Twt(ctx, v, t)
				if err != nil {
					s.fail(w, r, err)
					return
				}
				it.Latest = &lt
			}
		case errors.Is(err, store.ErrNotFound):
			it.Feed = s.view.Unknown(sg.Nick, sg.URL)
		default:
			s.fail(w, r, err)
			return
		}
		for _, id := range sg.By {
			ref, err := s.view.Ref(ctx, v, feeds[id])
			if err != nil {
				s.fail(w, r, err)
				return
			}
			it.SharedBy = append(it.SharedBy, ref)
		}
		items = append(items, it)
	}
	s.json(w, http.StatusOK, items)
}

// nicks suggests feeds for an @mention being typed.
func (s *Server) nicks(w http.ResponseWriter, r *http.Request) {
	v, err := s.who(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out, err := s.view.Nicks(r.Context(), v, r.URL.Query().Get("q"), 8)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.json(w, http.StatusOK, out)
}

// keepalive is how often an event stream pings, so that proxies don't
// time it out and the client knows it's alive.
const keepalive = 25 * time.Second

// events is the viewer's live event stream (SSE): their counts when it
// opens, then whatever happens that concerns them.
func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	v, err := s.who(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	counts, err := s.countsFor(r, v.UserID, v.HideBots)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	ch, stop := s.hub.Subscribe(v.UserID)
	defer stop()
	// A tab's stream ending (it closed, or lost the network) takes it out
	// of view, for push.
	if tab := r.URL.Query().Get("tab"); validTab(tab) {
		defer s.presence.set(v.UserID, tab, false, s.now())
	}
	// An app may stay open for days, unseen: it's no visit, which would
	// keep the web from ever saying what's new since the last one.
	app := state(r).app
	if app == nil {
		s.visitOpen(r.Context(), v.UserID)
		defer s.visitClose(v.UserID)
	}

	rc := http.NewResponseController(w)
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no") // nginx: don't buffer the stream
	w.WriteHeader(http.StatusOK)

	send := func(event string, data any) error {
		b, err := json.Marshal(data)
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, b); err != nil {
			return err
		}
		return rc.Flush()
	}
	if err := send(api.EventCounts, counts); err != nil {
		return
	}
	t := time.NewTicker(s.keepalive)
	defer t.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-s.stopping:
			return
		case e, open := <-ch:
			if !open { // the account was disabled or deleted
				return
			}
			if err := send(e.Name, e.Data); err != nil {
				return
			}
		case <-t.C:
			// An event, not a comment, which a client can't see: one that
			// hears nothing for a while knows its stream died quietly.
			if err := send(api.EventPing, struct{}{}); err != nil {
				return
			}
			if app != nil {
				if on, err := s.st.HasApp(r.Context(), app.ID); err == nil && !on {
					return // disconnected since
				}
				s.touchApp(r, app)
			}
		}
	}
}
