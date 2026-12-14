package server

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"git.mills.io/fastidious/twtxter-web/internal/api"
	"git.mills.io/fastidious/twtxter-web/internal/auth"
	"git.mills.io/fastidious/twtxter-web/internal/store"
)

// What connected apps copy, to read offline and in their own way.

func (s *Server) syncRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/sync", s.forApps(s.authed(s.syncChanges)))
	mux.HandleFunc("POST /api/twts/lookup", s.forApps(s.authed(s.lookupTwts)))
	mux.HandleFunc("POST /api/feeds/{id}/archive", s.forApps(s.authed(s.loadArchive)))
}

const (
	syncPage = 1000
	// How many changes one page looks through, whoever they're for.
	syncScan = 20_000
	// A conversation longer than this comes short of its latest twts.
	lookupMax = 5000
)

// syncEpochKey keeps a name for this database, part of every cursor: a pod
// set up anew numbers its changes from 1 again.
const syncEpochKey = "sync_epoch"

func (s *Server) loadSyncEpoch(ctx context.Context) error {
	b, err := s.st.KV(ctx, syncEpochKey)
	if errors.Is(err, store.ErrNotFound) {
		token, _ := auth.NewToken()
		b = []byte(token[:8])
		err = s.st.SetKV(ctx, syncEpochKey, b)
	}
	s.syncEpoch = string(b)
	return err
}

func (s *Server) syncCursor(seq int64) string { return s.syncEpoch + "." + strconv.FormatInt(seq, 10) }

// parseSyncCursor reads a cursor; ok is false for one that isn't this
// database's.
func (s *Server) parseSyncCursor(c string) (seq int64, ok bool) {
	if c == "" {
		return 0, true
	}
	num, found := strings.CutPrefix(c, s.syncEpoch+".")
	if !found {
		return 0, false
	}
	seq, err := strconv.ParseInt(num, 10, 64)
	return seq, err == nil && seq >= 0
}

func (s *Server) syncChanges(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	after, ok := s.parseSyncCursor(q.Get("since"))
	out := api.Sync{Twts: []api.SyncTwt{}, Gone: []api.SyncGone{}, Feeds: []api.SyncFeed{}}
	if !ok {
		out.Reset = true
		s.json(w, http.StatusOK, out)
		return
	}
	if id := q.Get("feed"); id != "" {
		s.syncFeed(w, r, id, after)
		return
	}
	ctx, uid := r.Context(), viewer(r).ID
	last, err := s.st.LastChange(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if after > last {
		// The database is an older copy of itself, put back.
		out.Reset = true
		s.json(w, http.StatusOK, out)
		return
	}
	upto := min(after+syncScan, last)
	cs, err := s.st.Changes(ctx, uid, after, upto, syncPage)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if len(cs) == syncPage {
		upto = cs[len(cs)-1].Seq
	}
	var ts []store.Twt
	for _, c := range cs {
		if c.Gone {
			out.Gone = append(out.Gone, api.SyncGone{FeedID: c.FeedID, Hash: c.Hash})
		} else {
			ts = append(ts, c.Twt)
		}
	}
	out.Cursor, out.More = s.syncCursor(upto), upto < last
	if out.Twts, out.Feeds, err = s.syncTwts(ctx, uid, ts); err != nil {
		s.fail(w, r, err)
		return
	}
	if !out.More {
		if out.Account, err = s.syncAccount(ctx, uid, q.Get("feeds")); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	s.json(w, http.StatusOK, out)
}

func (s *Server) syncFeed(w http.ResponseWriter, r *http.Request, id string, after int64) {
	n, err := strconv.ParseInt(id, 10, 64)
	var f store.Feed
	if err == nil {
		f, err = s.st.FeedByID(r.Context(), n)
	}
	if errors.Is(err, store.ErrNotFound) || errors.Is(err, strconv.ErrSyntax) || errors.Is(err, strconv.ErrRange) {
		s.problem(w, http.StatusNotFound, "not_found", "No such feed", "")
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	ts, err := s.st.FeedPage(r.Context(), viewer(r).ID, n, after, syncPage)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := api.Sync{Gone: []api.SyncGone{}, Cursor: s.syncCursor(after)}
	if len(ts) > 0 {
		out.Cursor, out.More = s.syncCursor(ts[len(ts)-1].ID), len(ts) == syncPage
	}
	if out.Twts, out.Feeds, err = s.syncTwts(r.Context(), viewer(r).ID, ts, f.ID); err != nil {
		s.fail(w, r, err)
		return
	}
	s.json(w, http.StatusOK, out)
}

// loadArchive has the pod read one more of a feed's archives, whose twts
// an app then gets with the feed's next pages.
func (s *Server) loadArchive(w http.ResponseWriter, r *http.Request) {
	f, ok := s.feedOr404(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	added, more, err := s.sync.LoadArchive(ctx, f.ID)
	if err != nil {
		s.log.Warn("archive", "feed", f.URL, "err", err)
		s.problem(w, http.StatusBadGateway, "archive_failed", "Couldn't load the archive", "The feed's server didn't hand it over. Try again later.")
		return
	}
	s.json(w, http.StatusOK, api.ArchiveLoaded{Added: added, More: more})
}

func (s *Server) lookupTwts(w http.ResponseWriter, r *http.Request) {
	var req api.TwtsRequest
	if !s.decode(w, r, &req) || s.tooManyHashes(w, req.Hashes) {
		return
	}
	ts, err := s.st.TwtsByHash(r.Context(), viewer(r).ID, req.Hashes, req.Conversations, lookupMax)
	out := api.Sync{Gone: []api.SyncGone{}}
	if err == nil {
		out.Twts, out.Feeds, err = s.syncTwts(r.Context(), viewer(r).ID, ts)
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.json(w, http.StatusOK, out)
}

func (s *Server) tooManyHashes(w http.ResponseWriter, hashes []string) bool {
	if len(hashes) <= api.MaxLookup {
		return false
	}
	s.problem(w, http.StatusUnprocessableEntity, "too_many", "Too many twts at once", "Ask for at most "+strconv.Itoa(api.MaxLookup)+".")
	return true
}

// syncTwts are twts for an app, and their feeds, with any others named.
func (s *Server) syncTwts(ctx context.Context, userID int64, ts []store.Twt, ids ...int64) ([]api.SyncTwt, []api.SyncFeed, error) {
	twts, feeds := make([]api.SyncTwt, 0, len(ts)), []api.SyncFeed{}
	seen := map[int64]bool{}
	for _, id := range ids {
		seen[id] = true
	}
	for _, t := range ts {
		twts = append(twts, api.SyncTwt{FeedID: t.FeedID, Hash: t.Hash, HashVersion: t.HashVersion, TsRaw: t.TsRaw, Text: t.Text, Archived: t.Archived, Held: t.Held})
		if !seen[t.FeedID] {
			seen[t.FeedID] = true
			ids = append(ids, t.FeedID)
		}
	}
	byID, err := s.st.FeedsByID(ctx, ids)
	if err != nil {
		return nil, nil, err
	}
	subs, err := s.st.Subscriptions(ctx, userID)
	if err != nil {
		return nil, nil, err
	}
	for _, id := range ids {
		if f, ok := byID[id]; ok {
			feeds = append(feeds, syncFeedOf(store.AppFeed{Feed: f, Kind: subs[id].Kind, Nick: subs[id].Nick}))
		}
	}
	return twts, feeds, nil
}

func syncFeedOf(a store.AppFeed) api.SyncFeed {
	f := a.Feed
	out := api.SyncFeed{
		ID: f.ID, URL: f.URL, HashURL: f.HashURL, Nick: f.Nick, Description: f.Description, Avatar: f.Avatar, Kind: f.Kind,
		Following: f.Following, Archives: f.Prev != "", Sub: a.Kind, As: a.Nick, Local: f.LocalUserID != 0, Error: f.Error,
	}
	for _, l := range f.Links {
		out.Links = append(out.Links, api.SyncLink{Title: l.Title, URL: l.URL})
	}
	return out
}

func (s *Server) syncAccount(ctx context.Context, userID int64, feedsTag string) (*api.SyncAccount, error) {
	out := &api.SyncAccount{MutedFeeds: []string{}, MutedThreads: []string{}, Filters: []api.Filter{}}
	feeds, err := s.st.AppFeeds(ctx, userID)
	if err != nil {
		return nil, err
	}
	for _, f := range feeds {
		out.Feeds = append(out.Feeds, syncFeedOf(f))
	}
	b, err := json.Marshal(out.Feeds)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(b)
	if out.FeedsTag = base64.RawURLEncoding.EncodeToString(sum[:12]); out.FeedsTag == feedsTag {
		out.Feeds = nil
	}
	if out.Unread, err = s.st.UnreadHashes(ctx, userID); err != nil {
		return nil, err
	}
	if out.Bookmarks, err = s.st.BookmarkHashes(ctx, userID); err != nil {
		return nil, err
	}
	muted, err := s.st.Muted(ctx, userID)
	if err != nil {
		return nil, err
	}
	for _, f := range muted {
		out.MutedFeeds = append(out.MutedFeeds, f.URL)
	}
	threads, err := s.st.MutedThreads(ctx, userID)
	if err != nil {
		return nil, err
	}
	for _, t := range threads {
		out.MutedThreads = append(out.MutedThreads, t.Root)
	}
	filters, err := s.st.Filters(ctx, userID)
	if err != nil {
		return nil, err
	}
	for _, f := range filters {
		out.Filters = append(out.Filters, s.filterOut(f))
	}
	out.Hold, err = s.holdOf(ctx, userID)
	return out, err
}

func (s *Server) holdOf(ctx context.Context, userID int64) (api.HoldState, error) {
	own, err := s.st.LocalFeed(ctx, userID)
	if errors.Is(err, store.ErrNotFound) {
		return api.HoldState{}, nil
	}
	if err != nil {
		return api.HoldState{}, err
	}
	held, err := s.st.HeldTwts(ctx, own.ID)
	if err != nil || len(held) == 0 {
		return api.HoldState{}, err
	}
	until, err := s.st.HoldUntil(ctx, userID)
	return api.HoldState{Pending: len(held), Until: unixMS(until)}, err
}
