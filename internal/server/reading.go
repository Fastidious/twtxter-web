package server

import (
	"context"
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"git.mills.io/fastidious/twtxter/fetch"
	"git.mills.io/fastidious/twtxter/twtxt"

	"git.mills.io/fastidious/twtxter-web/internal/api"
	"git.mills.io/fastidious/twtxter-web/internal/events"
	"git.mills.io/fastidious/twtxter-web/internal/store"
	"git.mills.io/fastidious/twtxter-web/internal/view"
)

// Reading depth: the divider, filters, mutes, peeks, archives and
// certificate review.

func (s *Server) reading(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/me/filters", s.forApps(s.authed(s.listFilters)))
	mux.HandleFunc("POST /api/me/filters", s.authed(s.addFilter))
	mux.HandleFunc("DELETE /api/me/filters/{id}", s.authed(s.deleteFilter))
	mux.HandleFunc("GET /api/mutes", s.forApps(s.authed(s.listMutes)))
	mux.HandleFunc("PUT /api/threads/{hash}/mute", s.forApps(s.authed(s.muteThread(true))))
	mux.HandleFunc("DELETE /api/threads/{hash}/mute", s.forApps(s.authed(s.muteThread(false))))
	mux.HandleFunc("POST /api/feeds/lookup", s.forApps(s.authed(s.limited(s.lookup))))
	mux.HandleFunc("POST /api/admin/certs/{server}/trust", s.authed(s.decideCert(true)))
	mux.HandleFunc("POST /api/admin/certs/{server}/keep", s.authed(s.decideCert(false)))
}

// Visits.

// visitGap is how long a person can be away, every tab closed, and still
// be on the same visit: a reload or a dropped connection isn't leaving.
const visitGap = 2 * time.Minute

type visits struct {
	mu   sync.Mutex
	open map[int64]int // user id: event streams open
}

// visitOpen counts an event stream opening: the first starts a visit.
func (s *Server) visitOpen(ctx context.Context, userID int64) {
	s.visits.mu.Lock()
	first := s.visits.open[userID] == 0
	s.visits.open[userID]++
	s.visits.mu.Unlock()
	if first {
		if err := s.st.VisitStart(ctx, userID, s.now(), visitGap); err != nil {
			s.log.Warn("visit", "err", err)
		}
	}
}

// visitClose counts an event stream closing: the last ends the visit.
func (s *Server) visitClose(userID int64) {
	s.visits.mu.Lock()
	s.visits.open[userID]--
	last := s.visits.open[userID] <= 0
	if last {
		delete(s.visits.open, userID)
	}
	s.visits.mu.Unlock()
	if last {
		if err := s.st.VisitEnd(context.Background(), userID, s.now()); err != nil {
			s.log.Warn("visit", "err", err)
		}
	}
}

// divider is "N new since you left" on the timeline's first page:
// twtxter's NewSince from the end of the viewer's last visit, above the
// first twt after the oldest new one. What the viewer's filters hide
// isn't counted: they couldn't read it.
func (s *Server) divider(ctx context.Context, v view.Viewer, l store.List) (*api.Divider, error) {
	since, err := s.st.VisitSince(ctx, v.UserID)
	if err != nil || since == 0 {
		return nil, err
	}
	all, err := s.st.NewSince(ctx, l, since)
	if err != nil {
		return nil, err
	}
	var hashes []string
	var oldest store.Twt
	n := 0
	for _, t := range all {
		if v.Hidden(t) {
			continue
		}
		if n < api.DividerHashes {
			hashes = append(hashes, t.Hash)
		}
		oldest = t
		n++
	}
	if n == 0 {
		return nil, nil
	}
	l.Before = store.Cursor{At: oldest.Created, Key: strconv.FormatInt(oldest.ID, 10)}
	l.Limit = 10
	after, _, err := s.listPage(ctx, v, l)
	if err != nil || len(after) == 0 {
		return nil, err // the new twts reach the end of the list
	}
	return &api.Divider{AfterHash: after[0].Hash, Count: n, Hashes: hashes}, nil
}

// listPage reads a page of a list as the viewer sees it: what their
// filters hide is left out, reading on until the page is full.
func (s *Server) listPage(ctx context.Context, v view.Viewer, l store.List) ([]store.Twt, string, error) {
	limit := l.Limit
	if limit <= 0 {
		limit = 30
	}
	var kept []store.Twt
	next := ""
	for round := 0; round < 8; round++ {
		ts, nx, err := s.st.Twts(ctx, l)
		if err != nil {
			return nil, "", err
		}
		for _, t := range ts {
			if !v.Hidden(t) {
				kept = append(kept, t)
			}
		}
		next = nx
		if len(kept) >= limit || nx == "" {
			break
		}
		if l.Before, err = store.ParseCursor(nx); err != nil {
			return nil, "", err
		}
	}
	if len(kept) > limit {
		kept = kept[:limit]
		last := kept[limit-1]
		next = store.Cursor{At: last.Created, Key: strconv.FormatInt(last.ID, 10)}.String()
	}
	return kept, next, nil
}

// archiveLoads is how many archive files one page of a feed's archive may
// fetch before it answers.
const archiveLoads = 5

// archivePage is a page of a feed's archived twts. The archive files load
// a file at a time as the list reaches the end of what the pod has; a page
// that has fetched archiveLoads of them while more remain ends with a
// cursor all the same, so the list asks again rather than stopping short.
func (s *Server) archivePage(ctx context.Context, v view.Viewer, l store.List) ([]store.Twt, string, error) {
	limit := l.Limit
	if limit <= 0 {
		limit = 30
	}
	for loads := 0; ; loads++ {
		ts, next, err := s.listPage(ctx, v, l)
		if err != nil || next != "" || len(ts) >= limit {
			return ts, next, err
		}
		if loads == archiveLoads {
			return ts, resume(l.Before, ts), nil
		}
		lctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		_, more, err := s.sync.LoadArchive(lctx, l.FeedID)
		cancel()
		if err != nil {
			s.log.Warn("archive", "feed", l.FeedID, "err", err)
			return ts, next, nil
		}
		if !more {
			// The chain's end: one last read for the file just loaded.
			ts, next, err = s.listPage(ctx, v, l)
			return ts, next, err
		}
	}
}

// resume is the cursor that carries on after a short page: past its last
// twt, or from where the page began when it holds none.
func resume(before store.Cursor, ts []store.Twt) string {
	if len(ts) > 0 {
		last := ts[len(ts)-1]
		return store.Cursor{At: last.Created, Key: strconv.FormatInt(last.ID, 10)}.String()
	}
	if before.Key == "" {
		before = store.Cursor{At: math.MaxInt64, Key: strconv.FormatInt(math.MaxInt64, 10)}
	}
	return before.String()
}

// Filters.

func (s *Server) filterOut(f store.Filter) api.Filter {
	return api.Filter{ID: f.ID, Kind: f.Kind, Value: f.Value, Action: f.Action, CreatedAt: f.CreatedAt}
}

func (s *Server) listFilters(w http.ResponseWriter, r *http.Request) {
	fs, err := s.st.Filters(r.Context(), viewer(r).ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := make([]api.Filter, 0, len(fs))
	for _, f := range fs {
		out = append(out, s.filterOut(f))
	}
	s.json(w, http.StatusOK, map[string][]api.Filter{"items": out})
}

func (s *Server) addFilter(w http.ResponseWriter, r *http.Request) {
	var req api.FilterRequest
	if !s.decode(w, r, &req) {
		return
	}
	f := store.Filter{Kind: req.Kind, Value: strings.TrimSpace(req.Value), Action: req.Action}
	if f.Action == "" {
		f.Action = "hide"
	}
	if f.Kind == "keyword" {
		f.Value = strings.Join(strings.Fields(f.Value), " ")
	}
	c, err := view.CompileFilter(f)
	if err != nil {
		s.problemFields(w, http.StatusUnprocessableEntity, "bad_filter", "That filter doesn't work", "", map[string]string{"value": err.Error()})
		return
	}
	ctx := r.Context()
	me := viewer(r).ID
	added, err := s.st.AddFilter(ctx, me, f, s.now())
	if errors.Is(err, store.ErrFilterExists) {
		s.problemFields(w, http.StatusConflict, "filter_exists", "You have that filter", "", map[string]string{"value": "You already have this filter."})
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	// What it hides is read: it brings no news, and leaves no count.
	if f.Action == "hide" {
		texts, err := s.st.UnreadTexts(ctx, me)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		var hashes []string
		for h, t := range texts {
			if c.Match(t) {
				hashes = append(hashes, h)
			}
		}
		if len(hashes) > 0 {
			changed, err := s.st.SetRead(ctx, me, hashes, true)
			if err != nil {
				s.fail(w, r, err)
				return
			}
			s.readChanged(ctx, me, changed, true)
		}
	}
	s.accountChanged(me)
	s.json(w, http.StatusCreated, s.filterOut(added))
}

func (s *Server) deleteFilter(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	err := s.st.DeleteFilter(r.Context(), viewer(r).ID, id)
	if errors.Is(err, store.ErrNotFound) {
		s.problem(w, http.StatusNotFound, "not_found", "No such filter", "")
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.accountChanged(viewer(r).ID)
	w.WriteHeader(http.StatusNoContent)
}

// kept is what of some new twts reaches a person: their hide filters
// leave some out, and those are marked read; muted conversations bring no
// news either, nor a bot's feed for someone who hides bots.
func (s *Server) kept(ctx context.Context, userID int64, feed store.Feed, twts []store.Twt) []store.Twt {
	if feed.LocalUserID == userID {
		return twts
	}
	if feed.Bot() {
		if set, err := s.settingsOf(ctx, userID); err == nil && set.HideBots {
			return nil
		}
	}
	fs, err := view.LoadFilters(ctx, s.st, userID)
	if err != nil {
		s.log.Warn("filters", "err", err)
	}
	var out []store.Twt
	var hidden []string
	for _, t := range twts {
		if h, _ := view.Filtered(fs, t.Text); h {
			hidden = append(hidden, t.Hash)
			continue
		}
		if muted, err := s.st.ThreadMuted(ctx, userID, t.Root); err == nil && muted {
			continue
		}
		out = append(out, t)
	}
	if len(hidden) > 0 {
		if _, err := s.st.SetRead(ctx, userID, hidden, true); err != nil {
			s.log.Warn("filters", "err", err)
		}
	}
	return out
}

// Mutes.

func (s *Server) listMutes(w http.ResponseWriter, r *http.Request) {
	v, err := s.who(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	ctx := r.Context()
	feeds, err := s.st.Muted(ctx, v.UserID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := api.Mutes{Feeds: []api.FeedRef{}, Threads: []api.MutedThread{}}
	for _, f := range feeds {
		ref, err := s.view.Ref(ctx, v, f)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		out.Feeds = append(out.Feeds, ref)
	}
	threads, err := s.st.MutedThreads(ctx, v.UserID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	for _, mt := range threads {
		m := api.MutedThread{Root: mt.Root, MutedAt: mt.MutedAt}
		if t, err := s.st.TwtByHash(ctx, mt.Root); err == nil && t.Present {
			tw, err := s.view.Twt(ctx, v, t)
			if err != nil {
				s.fail(w, r, err)
				return
			}
			m.Twt = &tw
		}
		out.Threads = append(out.Threads, m)
	}
	s.json(w, http.StatusOK, out)
}

func (s *Server) muteThread(on bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		root := r.PathValue("hash")
		switch t, err := s.st.TwtByHash(ctx, root); {
		case err == nil:
			root = t.Root
		case !errors.Is(err, store.ErrNotFound):
			s.fail(w, r, err)
			return
		case on:
			s.problem(w, http.StatusNotFound, "not_found", "No such twt", "")
			return
		} // unmuting works by a root the pod no longer has
		if err := s.st.SetThreadMute(ctx, viewer(r).ID, root, on, s.now()); err != nil {
			s.fail(w, r, err)
			return
		}
		s.pushCounts(ctx, viewer(r).ID)
		w.WriteHeader(http.StatusNoContent)
	}
}

// Peeks.

// lookup opens a feed by its URL, peeking at it when the pod doesn't keep
// it fresh.
func (s *Server) lookup(w http.ResponseWriter, r *http.Request) {
	var req api.LookupRequest
	if !s.decode(w, r, &req) {
		return
	}
	u := strings.TrimSpace(req.URL)
	if !fetch.Supported(u) || len(u) > 2048 {
		s.problemFields(w, http.StatusUnprocessableEntity, "bad_url", "That doesn't look like a feed URL",
			"A feed URL starts with https://, http://, gemini:// or gopher://.", map[string]string{"url": "Enter the feed's full URL."})
		return
	}
	v, err := s.who(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	ctx := r.Context()
	f, err := s.st.FeedByNorm(ctx, twtxt.NormalizeFeedURL(u))
	if errors.Is(err, store.ErrNotFound) {
		f, err = s.st.EnsureFeed(ctx, u, twtxt.NormalizeFeedURL(u), s.now())
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	pctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	if peeked, err := s.sync.Peek(pctx, f); err != nil {
		s.log.Warn("peek", "feed", f.URL, "err", err)
	} else {
		f = peeked
	}
	cancel()
	s.view.Invalidate()
	out, err := s.view.Feed(ctx, v, f)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.json(w, http.StatusOK, out)
}

// peekSuggestions fetches, in the background, suggested feeds the pod has
// never fetched, so Discover can show what they write; the viewer hears
// of each with feed.status.
func (s *Server) peekSuggestions(userID int64, sgs []store.Suggestion) {
	n := 0
	for _, sg := range sgs {
		if n == 4 {
			return
		}
		if _, busy := s.peeking.LoadOrStore(sg.Norm, true); busy {
			continue
		}
		f, err := s.st.FeedByNorm(context.Background(), sg.Norm)
		if err == nil && (f.LocalUserID != 0 || f.LastFetch != 0) {
			s.peeking.Delete(sg.Norm)
			continue
		}
		n++
		s.background.Add(1)
		go func() {
			defer s.background.Done()
			defer s.peeking.Delete(sg.Norm)
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if errors.Is(err, store.ErrNotFound) {
				if f, err = s.st.EnsureFeed(ctx, sg.URL, sg.Norm, s.now()); err != nil {
					return
				}
			}
			f, err := s.sync.Peek(ctx, f)
			if err != nil {
				return
			}
			s.view.Invalidate()
			s.feedStatus(ctx, userID, f)
		}()
	}
}

// feedStatus tells a person a feed's status changed.
func (s *Server) feedStatus(ctx context.Context, userID int64, f store.Feed) {
	set, err := s.settingsOf(ctx, userID)
	if err != nil {
		return
	}
	v, err := s.view.Viewer(ctx, userID, set.HideBots)
	if err != nil {
		return
	}
	ref, err := s.view.Ref(ctx, v, f)
	if err != nil {
		return
	}
	status := f.Status
	if status == "new" {
		status = "ok"
	}
	s.hub.Publish(userID, events.Event{Name: api.EventFeedStatus, Data: api.FollowItem{Feed: ref, Status: status}})
}

// Certificates.

// certReview is the certificate change waiting for a feed, if any.
func (s *Server) certReview(ctx context.Context, f store.Feed) *api.CertReview {
	if f.Status != "cert_changed" {
		return nil
	}
	server := fetch.PinKey(f.URL)
	p, err := s.st.PendingPinOf(ctx, server)
	if err != nil {
		return nil
	}
	return &api.CertReview{Server: p.Server, Name: fetch.ServerName(p.Server), Trusted: p.Trusted, TrustedAt: p.TrustedAt,
		TrustedUntil: p.TrustedUntil, Presented: p.Presented, PresentedUntil: p.PresentedUntil}
}

func (s *Server) decideCert(trust bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !viewer(r).IsAdmin {
			s.problem(w, http.StatusForbidden, "not_admin", "Only an admin can decide", "")
			return
		}
		ctx := r.Context()
		server := r.PathValue("server")
		var err error
		if trust {
			var req api.CertDecision
			if !s.decode(w, r, &req) {
				return
			}
			p, perr := s.st.PendingPinOf(ctx, server)
			switch {
			case errors.Is(perr, store.ErrNotFound):
				err = perr
			case perr != nil:
				s.fail(w, r, perr)
				return
			case p.Presented != req.Fingerprint:
				s.problem(w, http.StatusConflict, "cert_moved", "The server presents another certificate now",
					"Review its new fingerprint before trusting it.")
				return
			default:
				err = s.sync.TrustCert(ctx, server, req.Fingerprint)
			}
		} else {
			err = s.st.KeepPin(ctx, server)
		}
		if errors.Is(err, store.ErrNotFound) {
			s.problem(w, http.StatusNotFound, "not_found", "No certificate is waiting for review there", "")
			return
		}
		if err != nil {
			s.fail(w, r, err)
			return
		}
		s.log.Info("certificate review", "server", server, "trusted", trust, "by", viewer(r).Nick)
		w.WriteHeader(http.StatusNoContent)
	}
}
