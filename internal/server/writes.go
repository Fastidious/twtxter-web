package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"git.mills.io/fastidious/twtxter/fetch"
	"git.mills.io/fastidious/twtxter/twtxt"

	"git.mills.io/fastidious/twtxter-web/internal/api"
	"git.mills.io/fastidious/twtxter-web/internal/events"
	"git.mills.io/fastidious/twtxter-web/internal/pod"
	"git.mills.io/fastidious/twtxter-web/internal/store"
	"git.mills.io/fastidious/twtxter-web/internal/view"
)

// writes registers posting, editing and the viewer's feed.
func (s *Server) writes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/twts", s.forApps(s.authed(s.post)))
	mux.HandleFunc("PATCH /api/twts/{hash}", s.forApps(s.authed(s.edit)))
	mux.HandleFunc("DELETE /api/twts/{hash}", s.forApps(s.authed(s.deleteTwt)))
	mux.HandleFunc("POST /api/holds/release", s.forApps(s.authed(s.releaseHold)))
	mux.HandleFunc("GET /api/me/profile", s.forApps(s.authed(s.getProfile)))
	mux.HandleFunc("PUT /api/me/profile", s.forApps(s.authed(s.putProfile)))
	mux.HandleFunc("POST /api/me/import", s.authed(s.limited(s.importFeed)))
}

// lineSep is how a twt keeps its line breaks on its one line.
const lineSep = " "

func (s *Server) holdFor(ctx context.Context, userID int64) time.Duration {
	set, err := s.settingsOf(ctx, userID)
	if err != nil {
		return 0
	}
	return time.Duration(set.HoldSeconds) * time.Second
}

func (s *Server) post(w http.ResponseWriter, r *http.Request) {
	var req api.PostRequest
	if !s.decode(w, r, &req) {
		return
	}
	v, err := s.who(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	ctx := r.Context()
	text, err := s.view.ExpandMentions(ctx, v, req.Text, req.Picked)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	text = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\n", lineSep))
	images, uploads, why := s.attach(ctx, v.UserID, req.Images)
	if why != "" {
		s.problem(w, http.StatusUnprocessableEntity, "bad_images", why, "")
		return
	}
	if len(images) > 0 {
		// Each image on a line of its own, after the text.
		text = strings.TrimSpace(strings.Join(append([]string{text}, images...), lineSep))
	}
	if text == "" {
		s.problem(w, http.StatusUnprocessableEntity, "empty_twt", "Write something first", "")
		return
	}
	var parent *store.Twt
	if req.ReplyTo != "" {
		t, ok := s.twtOr404(w, r, req.ReplyTo)
		if !ok {
			return
		}
		parent = &t
		quote := strings.TrimSpace(strings.ReplaceAll(req.Quote, "\n", lineSep))
		if req.Whole {
			text = wholeReply(view.ReplySubject(t, req.Branch), text, quote)
		} else {
			pre, err := s.view.Prefill(ctx, v, t, req.Branch)
			if err != nil {
				s.fail(w, r, err)
				return
			}
			if quote != "" {
				text = quote + lineSep + lineSep + text
			}
			// A body that starts with a quote, kept or typed, goes on the next
			// line, after ", re:" when a mention comes before it.
			text = twtxt.JoinAddressing(pre.Prefix, text)
		}
	}
	t, err := s.sync.Post(ctx, v.UserID, text, s.holdFor(ctx, v.UserID))
	if errors.Is(err, pod.ErrEmpty) {
		s.problem(w, http.StatusUnprocessableEntity, "empty_twt", "Write something first", "")
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.st.UseUploads(ctx, uploads, s.now().UnixMilli()); err != nil {
		s.log.Warn("uploads", "err", err)
	}
	if v, err = s.who(r); err != nil {
		s.fail(w, r, err)
		return
	}
	out, err := s.view.Twt(ctx, v, t)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if parent != nil {
		// The answered twt's reply count, in the author's other tabs.
		s.hub.Publish(v.UserID, events.Event{Name: api.EventTwtUpdated, Data: api.TwtChanged{Hash: parent.Hash, Root: parent.Root}})
	}
	s.json(w, http.StatusCreated, out)
}

// wholeReply lays a reply out after its subject when its text starts with
// the mentions that address it, as the composer shows them: a kept quote
// goes after those mentions, so the reply reads "@<nick url>, re:" and the
// quote on the next line, as an edit (twtxt.JoinEdit) lays it out too. A
// mention written onto what follows it, "@<nick url>, I think…", is the
// text's first word, and the quote goes before it.
func wholeReply(subject, text, quote string) string {
	if quote != "" {
		addr, rest := twtxt.SplitAddressing(subject + " " + text)
		mentions := strings.TrimSpace(addr[len(subject):])
		text = mentions + lineSep + quote + lineSep + lineSep + strings.TrimLeft(rest, " \t"+lineSep)
	}
	return twtxt.JoinEdit(subject, text)
}

func (s *Server) ownTwtProblem(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, pod.ErrNotOwn):
		s.problem(w, http.StatusNotFound, "not_found", "Not one of your twts", "Only your own twts, still in your feed, can be changed.")
	case errors.Is(err, pod.ErrEmpty):
		s.problem(w, http.StatusUnprocessableEntity, "empty_twt", "Write something first", "")
	default:
		s.fail(w, r, err)
	}
}

func (s *Server) edit(w http.ResponseWriter, r *http.Request) {
	var req api.EditRequest
	if !s.decode(w, r, &req) {
		return
	}
	v, err := s.who(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	ctx := r.Context()
	body, err := s.view.ExpandMentions(ctx, v, req.Text, req.Picked)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	body = strings.ReplaceAll(strings.ReplaceAll(body, "\r\n", "\n"), "\n", lineSep)
	old, edited, err := s.sync.Edit(ctx, v.UserID, r.PathValue("hash"), body, req.Whole, s.holdFor(ctx, v.UserID))
	if err != nil {
		s.ownTwtProblem(w, r, err)
		return
	}
	out, err := s.view.Twt(ctx, v, edited)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.hub.Publish(v.UserID, events.Event{Name: api.EventTwtUpdated, Data: api.TwtChanged{Hash: old.Hash, Root: old.Root, Twt: &out}})
	s.json(w, http.StatusOK, out)
}

func (s *Server) deleteTwt(w http.ResponseWriter, r *http.Request) {
	u := viewer(r)
	t, err := s.sync.Delete(r.Context(), u.ID, r.PathValue("hash"))
	if err != nil {
		s.ownTwtProblem(w, r, err)
		return
	}
	if t.Held {
		// Others never saw it; the author's other tabs hear of it here.
		s.hub.Publish(u.ID, events.Event{Name: api.EventTwtDeleted, Data: api.TwtChanged{Hash: t.Hash, Root: t.Root}})
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) releaseHold(w http.ResponseWriter, r *http.Request) {
	n, err := s.sync.Release(r.Context(), viewer(r).ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.json(w, http.StatusOK, map[string]int{"released": n})
}

func (s *Server) getProfile(w http.ResponseWriter, r *http.Request) {
	out, err := s.profile(r.Context(), *viewer(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.json(w, http.StatusOK, out)
}

func (s *Server) profile(ctx context.Context, u store.User) (api.Profile, error) {
	f, err := s.ownFeed(ctx, u)
	if err != nil {
		return api.Profile{}, err
	}
	links, err := s.checkedLinks(ctx, f, true)
	if err != nil {
		return api.Profile{}, err
	}
	out := api.Profile{Description: f.Description, Links: append([]api.Link{}, links...), FollowsPublic: u.FollowsPublic, StampClient: &u.StampClient, URL: f.HashURL}
	if out.URL == "" {
		out.URL = f.URL
	}
	if f.Avatar != "" {
		out.Avatar = view.AvatarPath(f)
	}
	out.CanImport = s.sync.CanImport(ctx, u.ID) == nil
	return out, nil
}

func (s *Server) putProfile(w http.ResponseWriter, r *http.Request) {
	var req api.Profile
	if !s.decode(w, r, &req) {
		return
	}
	if len(req.Description) > 500 || len(req.Links) > 12 {
		s.problem(w, http.StatusUnprocessableEntity, "too_long", "Too much to say", "A description up to 500 characters, and up to 12 links.")
		return
	}
	pr := pod.Profile{Description: req.Description, StampClient: req.StampClient}
	for _, l := range req.Links {
		u := strings.TrimSpace(l.URL)
		if u == "" {
			continue
		}
		if !strings.HasPrefix(u, "https://") && !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "gemini://") && !strings.HasPrefix(u, "gopher://") {
			s.problemFields(w, http.StatusUnprocessableEntity, "bad_link", "A link needs a full address", "", map[string]string{"links": u + " isn't a full address."})
			return
		}
		pr.Links = append(pr.Links, twtxt.Link{Text: l.Title, URL: u})
	}
	ctx := r.Context()
	u := viewer(r)
	if err := s.sync.SetProfile(ctx, u.ID, pr); err != nil {
		s.fail(w, r, err)
		return
	}
	if req.FollowsPublic != u.FollowsPublic {
		if err := s.sync.SetFollowsPublic(ctx, u.ID, req.FollowsPublic); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	fresh, err := s.st.UserByID(ctx, u.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	*u = fresh
	s.getProfile(w, r)
}

// HoldChanged implements pod.Notifier.
func (s *Server) HoldChanged(_ context.Context, userID int64, pending int, until time.Time) {
	st := api.HoldState{Pending: pending}
	if !until.IsZero() && pending > 0 {
		st.Until = until.UnixMilli()
	}
	s.hub.Publish(userID, events.Event{Name: api.EventHold, Data: st})
}

// TwtsGone implements pod.Notifier: twts deleted or edited away leave the
// counts of whoever hadn't read them, and for a feed of the pod's,
// everyone's pages, its author's included: they were in their Pod tab.
func (s *Server) TwtsGone(ctx context.Context, feed store.Feed, hashes []string) {
	// The counts first: a stream holds only so many events, and a lot of
	// twts gone at once would crowd them out.
	unread, err := s.st.UnreadBy(ctx, feed.ID, hashes)
	if err != nil {
		s.log.Error("notify", "err", err)
	}
	for _, uid := range unread {
		s.pushCounts(ctx, uid)
	}
	if feed.LocalUserID == 0 {
		// An open list keeps a feed elsewhere's twts until it's next
		// loaded: each of these events loads it again, under its reader,
		// and a feed that rotates drops hundreds of twts at once.
		return
	}
	users, err := s.st.Users(ctx)
	if err != nil {
		s.log.Error("notify", "err", err)
		return
	}
	for _, h := range hashes {
		root := h
		if t, err := s.st.TwtByHash(ctx, h); err == nil {
			root = t.Root
		}
		for _, u := range users {
			s.hub.Publish(u.ID, events.Event{Name: api.EventTwtDeleted, Data: api.TwtChanged{Hash: h, Root: root}})
		}
	}
	s.view.Invalidate()
}

// feedFile matches what the pod serves of a person's feed: the feed, its
// archives and its avatar.
var feedFile = regexp.MustCompile(`^/~([a-z0-9_]+)/([a-z0-9][a-z0-9_.-]*\.(?:txt|png|jpg))$`)

// serveFeedFile serves /~nick/twtxt.txt and the files beside it. It's
// public: a feed is for anyone to read.
func (s *Server) serveFeedFile(w http.ResponseWriter, r *http.Request) bool {
	m := feedFile.FindStringSubmatch(r.URL.Path)
	if m == nil {
		return false
	}
	u, err := s.st.UserByNick(r.Context(), m[1])
	if errors.Is(err, store.ErrNotFound) || (err == nil && u.Disabled) {
		http.NotFound(w, r)
		return true
	}
	if err != nil {
		s.fail(w, r, err)
		return true
	}
	if m[2] == "twtxt.txt" {
		s.sawReader(r, u.ID)
	}
	s.serveFile(w, r, filepath.Join(s.sync.FeedDir(u.ID), m[2]))
	return true
}

// serveFile serves one of a feed's files with an ETag of its contents, so
// readers that send it back get a 304 when nothing changed.
func (s *Server) serveFile(w http.ResponseWriter, r *http.Request, path string) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.IsDir() {
		http.NotFound(w, r)
		return
	}
	sum := sha256.New()
	if _, err := f.WriteTo(sum); err != nil {
		s.fail(w, r, err)
		return
	}
	if _, err := f.Seek(0, 0); err != nil {
		s.fail(w, r, err)
		return
	}
	h := w.Header()
	h.Set("ETag", `"`+hex.EncodeToString(sum.Sum(nil)[:16])+`"`)
	switch filepath.Ext(path) {
	case ".txt":
		h.Set("Content-Type", "text/plain; charset=utf-8")
	case ".jpg":
		h.Set("Content-Type", "image/jpeg")
	default:
		h.Set("Content-Type", "image/png")
	}
	h.Set("Cache-Control", "no-cache")
	h.Set("Content-Security-Policy", "sandbox")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Access-Control-Allow-Origin", "*")
	http.ServeContent(w, r, "", st.ModTime(), f)
}

// importFeed starts bringing an existing feed into the viewer's empty one.
// It answers 202 at once; import events tell how it goes.
func (s *Server) importFeed(w http.ResponseWriter, r *http.Request) {
	var req api.ImportRequest
	if !s.decode(w, r, &req) {
		return
	}
	src := strings.TrimSpace(req.URL)
	if !fetch.Supported(src) || len(src) > 2048 {
		s.problemFields(w, http.StatusUnprocessableEntity, "bad_url", "That doesn't look like a feed URL",
			"A feed URL starts with https://, http://, gemini:// or gopher://.", map[string]string{"url": "Enter the feed's full URL."})
		return
	}
	u := viewer(r)
	if err := s.sync.CanImport(r.Context(), u.ID); errors.Is(err, pod.ErrNotEmpty) {
		s.problem(w, http.StatusConflict, "feed_not_empty", "Your feed here already has twts",
			"A feed can be imported only before you post here, so the two never mix.")
		return
	} else if err != nil {
		s.fail(w, r, err)
		return
	}
	if _, busy := s.importing.LoadOrStore(u.ID, true); busy {
		s.problem(w, http.StatusConflict, "import_running", "An import is already running", "")
		return
	}
	// The feed comes with its readers: they're no news.
	if err := s.st.QuietFollowers(r.Context(), u.ID, s.now().Add(store.FollowersQuiet)); err != nil {
		s.importing.Delete(u.ID)
		s.fail(w, r, err)
		return
	}
	s.imports.Add(1)
	go func() {
		defer s.imports.Done()
		defer s.importing.Delete(u.ID)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		_, err := s.sync.Import(ctx, u.ID, src, func(p pod.ImportProgress) {
			s.hub.Publish(u.ID, events.Event{Name: api.EventImport, Data: api.ImportProgress{
				Stage: p.Stage, Twts: p.Twts, Archives: p.Archives, Follows: p.Follows, Error: p.Err}})
		})
		if err != nil {
			s.log.Warn("import failed", "user", u.Nick, "url", src, "err", err)
		}
		s.view.Invalidate()
		s.pushCounts(context.Background(), u.ID)
		s.sweepFollowers(context.Background())
	}()
	s.json(w, http.StatusAccepted, api.ImportProgress{Stage: "fetching"})
}
