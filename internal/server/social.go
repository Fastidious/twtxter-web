package server

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"unicode"

	"git.mills.io/fastidious/twtxter/fetch"
	"git.mills.io/fastidious/twtxter/twtxt"

	"git.mills.io/fastidious/twtxter-web/internal/api"
	"git.mills.io/fastidious/twtxter-web/internal/events"
	"git.mills.io/fastidious/twtxter-web/internal/store"
	"git.mills.io/fastidious/twtxter-web/internal/view"
)

// social registers following, muting, and marking twts read or kept.
func (s *Server) social(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/follows", s.forApps(s.authed(s.follow)))
	mux.HandleFunc("PATCH /api/follows/{id}", s.forApps(s.authed(s.renameFollow)))
	mux.HandleFunc("DELETE /api/follows/{id}", s.forApps(s.authed(s.unfollow)))
	mux.HandleFunc("PUT /api/mutes/{id}", s.forApps(s.authed(s.mute(true))))
	mux.HandleFunc("DELETE /api/mutes/{id}", s.forApps(s.authed(s.mute(false))))
	mux.HandleFunc("PUT /api/twts/{hash}/read", s.forApps(s.authed(s.markRead(true))))
	mux.HandleFunc("DELETE /api/twts/{hash}/read", s.forApps(s.authed(s.markRead(false))))
	mux.HandleFunc("POST /api/read", s.forApps(s.authed(s.markManyRead)))
	mux.HandleFunc("PUT /api/twts/{hash}/bookmark", s.forApps(s.authed(s.bookmark(true))))
	mux.HandleFunc("DELETE /api/twts/{hash}/bookmark", s.forApps(s.authed(s.bookmark(false))))
}

func (s *Server) follow(w http.ResponseWriter, r *http.Request) {
	var req api.FollowRequest
	if !s.decode(w, r, &req) {
		return
	}
	u := strings.TrimSpace(req.URL)
	if !fetch.Supported(u) || len(u) > 2048 {
		s.problemFields(w, http.StatusUnprocessableEntity, "bad_url", "That doesn't look like a feed URL",
			"A feed URL starts with https://, http://, gemini:// or gopher://.", map[string]string{"url": "Enter the feed's full URL."})
		return
	}
	ctx := r.Context()
	me := viewer(r)
	norm := twtxt.NormalizeFeedURL(u)
	own, err := s.ownFeed(ctx, *me)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if norm == own.Norm {
		s.problem(w, http.StatusUnprocessableEntity, "own_feed", "That's your own feed", "")
		return
	}
	f, err := s.st.EnsureFeed(ctx, u, norm, s.now())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if f.LocalUserID == me.ID {
		// Another address of it: a custom domain, or where it came from.
		s.problem(w, http.StatusUnprocessableEntity, "own_feed", "That's your own feed", "")
		return
	}
	nick, ok := s.nameFor(w, f, req.Nick)
	if !ok {
		return
	}
	if err := s.st.Subscribe(ctx, me.ID, f.ID, nick, s.now()); err != nil {
		s.fail(w, r, err)
		return
	}
	if f.LocalUserID == 0 && f.Status == "new" {
		if err := s.sync.FetchSoon(ctx, f.ID); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	s.followed(w, r, f, http.StatusCreated)
}

// renameFollow gives a feed the viewer follows a name of their own.
func (s *Server) renameFollow(w http.ResponseWriter, r *http.Request) {
	var req api.RenameRequest
	if !s.decode(w, r, &req) {
		return
	}
	f, ok := s.feedOr404(w, r)
	if !ok {
		return
	}
	nick, ok := s.nameFor(w, f, req.Nick)
	if !ok {
		return
	}
	if err := s.st.RenameFollow(r.Context(), viewer(r).ID, f.ID, nick); errors.Is(err, store.ErrNotFound) {
		s.problem(w, http.StatusNotFound, "not_found", "You don't follow that feed", "Only feeds you follow have a name of your own.")
		return
	} else if err != nil {
		s.fail(w, r, err)
		return
	}
	s.followed(w, r, f, http.StatusOK)
}

// nameFor is the name a viewer wants to call a feed by, "" when that's its
// own nick. It goes into "# follow" lines and mentions, "@<name url>":
// spaces become underscores, as in twtxter, and what would break either is
// refused.
func (s *Server) nameFor(w http.ResponseWriter, f store.Feed, nick string) (string, bool) {
	nick = strings.Join(strings.Fields(nick), "_")
	if strings.ContainsFunc(nick, func(c rune) bool { return c == '<' || c == '>' || !unicode.IsPrint(c) }) {
		s.problemFields(w, http.StatusUnprocessableEntity, "bad_nick", "That name doesn't work", "", map[string]string{"nick": "A name can't have < or > in it."})
		return "", false
	}
	if len(nick) > 64 { // what the store keeps
		s.problemFields(w, http.StatusUnprocessableEntity, "bad_nick", "That name is too long", "", map[string]string{"nick": "Use a shorter one."})
		return "", false
	}
	if nick == f.Nick {
		nick = ""
	}
	return nick, true
}

// followed writes a follow, new or renamed, to the viewer's feed and
// answers with the feed as they see it now.
func (s *Server) followed(w http.ResponseWriter, r *http.Request, f store.Feed, status int) {
	ctx := r.Context()
	s.view.Invalidate()
	v, err := s.who(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	ref, err := s.view.Ref(ctx, v, f)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.sync.SetFollow(ctx, v.UserID, ref.Nick, f.URL, true); err != nil {
		s.fail(w, r, err)
		return
	}
	s.pushCounts(ctx, v.UserID)
	s.json(w, status, ref)
}

func (s *Server) unfollow(w http.ResponseWriter, r *http.Request) {
	f, ok := s.feedOr404(w, r)
	if !ok {
		return
	}
	if err := s.st.Unsubscribe(r.Context(), viewer(r).ID, f.ID); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.sync.SetFollow(r.Context(), viewer(r).ID, "", f.URL, false); err != nil {
		s.fail(w, r, err)
		return
	}
	s.pushCounts(r.Context(), viewer(r).ID)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) mute(on bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		f, ok := s.feedOr404(w, r)
		if !ok {
			return
		}
		if err := s.st.SetMute(r.Context(), viewer(r).ID, f.ID, on); err != nil {
			s.fail(w, r, err)
			return
		}
		s.pushCounts(r.Context(), viewer(r).ID)
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *Server) markRead(read bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := s.twtOr404(w, r, r.PathValue("hash")); !ok {
			return
		}
		changed, err := s.st.SetRead(r.Context(), viewer(r).ID, []string{r.PathValue("hash")}, read)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		s.readChanged(r.Context(), viewer(r).ID, changed, read)
		w.WriteHeader(http.StatusNoContent)
	}
}

// markManyRead marks everything in a view read, or the twts named read or
// unread.
func (s *Server) markManyRead(w http.ResponseWriter, r *http.Request) {
	var req api.ReadRequest
	if !s.decode(w, r, &req) {
		return
	}
	if req.View == "" && req.Hashes != nil {
		if s.tooManyHashes(w, req.Hashes) {
			return
		}
		changed, err := s.st.SetRead(r.Context(), viewer(r).ID, req.Hashes, !req.Unread)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		s.readChanged(r.Context(), viewer(r).ID, changed, !req.Unread)
		s.json(w, http.StatusOK, map[string]int{"marked": len(changed)})
		return
	}
	v, err := s.who(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	changed, err := s.markViewRead(r.Context(), v, req)
	switch {
	case errors.Is(err, errBadView):
		s.problem(w, http.StatusUnprocessableEntity, "bad_view", "No such view", "")
		return
	case errors.Is(err, store.ErrNotFound):
		s.problem(w, http.StatusNotFound, "not_found", "No such feed", "")
		return
	case err != nil:
		s.fail(w, r, err)
		return
	}
	s.readChanged(r.Context(), v.UserID, changed, true)
	s.json(w, http.StatusOK, map[string]int{"marked": len(changed)})
}

var errBadView = errors.New("no such view")

// markViewRead marks everything in a request's view read, and returns the
// hashes of the twts that weren't.
func (s *Server) markViewRead(ctx context.Context, v view.Viewer, req api.ReadRequest) ([]string, error) {
	l := store.List{UserID: v.UserID, View: req.View, HideBots: v.HideBots}
	switch req.View {
	case "timeline", "unread", "mentions", "pod", "bookmarks":
		return s.st.MarkListRead(ctx, l)
	case "conversations":
		l.View = "timeline"
		return s.st.MarkConversationsRead(ctx, l)
	case "feed":
		if _, err := s.st.FeedByID(ctx, req.FeedID); err != nil {
			return nil, err
		}
		l.FeedID = req.FeedID
		changed, err := s.st.MarkListRead(ctx, l)
		if err != nil {
			return nil, err
		}
		l.Archived = true
		archived, err := s.st.MarkListRead(ctx, l)
		return append(changed, archived...), err
	case "thread":
		// Its root, or what it's called while the pod hasn't seen it.
		root := req.Hash
		if t, err := s.st.TwtByHash(ctx, req.Hash); err == nil {
			root = t.Root
		} else if !errors.Is(err, store.ErrNotFound) {
			return nil, err
		}
		return s.st.MarkThreadRead(ctx, v.UserID, root)
	}
	return nil, errBadView
}

// readChanged tells the user's other tabs and devices.
func (s *Server) readChanged(ctx context.Context, userID int64, hashes []string, read bool) {
	if len(hashes) > 0 {
		s.hub.Publish(userID, events.Event{Name: api.EventRead, Data: api.ReadChange{Hashes: hashes, Read: read}})
	}
	s.pushCounts(ctx, userID)
}

func (s *Server) bookmark(on bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		err := s.st.SetBookmark(r.Context(), viewer(r).ID, r.PathValue("hash"), on, s.now())
		if errors.Is(err, store.ErrNotFound) {
			s.problem(w, http.StatusNotFound, "not_found", "No such twt", "")
			return
		}
		if err != nil {
			s.fail(w, r, err)
			return
		}
		s.accountChanged(viewer(r).ID)
		w.WriteHeader(http.StatusNoContent)
	}
}

// accountChanged tells a person's connected apps that something they keep
// changed, which no other event says.
func (s *Server) accountChanged(userID int64) {
	s.hub.Publish(userID, events.Event{Name: api.EventAccount, Data: struct{}{}})
}

// pushCounts sends a user's unread counts to their open streams.
func (s *Server) pushCounts(ctx context.Context, userID int64) {
	if !s.hub.Listening(userID) {
		return
	}
	set, err := s.settingsOf(ctx, userID)
	if err != nil {
		return
	}
	c, err := s.unreadCounts(ctx, userID, set.HideBots)
	if err != nil {
		return
	}
	s.hub.Publish(userID, events.Event{Name: api.EventCounts, Data: c})
}

// NewTwts implements pod.Notifier: the "N new twts" pill for those whose
// timeline grew, a mention for those mentioned or answered, and fresh
// counts for all of them.
func (s *Server) NewTwts(ctx context.Context, feed store.Feed, twts []store.Twt, first bool) {
	subs, err := s.st.Subscribers(ctx, feed.ID)
	if err != nil {
		s.log.Error("notify", "err", err)
		return
	}
	// Those who muted the feed see none of it, so hear nothing of it.
	muted, err := s.st.Muters(ctx, feed.ID)
	if err != nil {
		s.log.Error("notify", "err", err)
		return
	}
	touched := map[int64]bool{}
	// What each person's filters and muted conversations leave of them.
	keptFor := map[int64]map[string]bool{}
	kept := func(uid int64) map[string]bool {
		if k, ok := keptFor[uid]; ok {
			return k
		}
		k := map[string]bool{}
		for _, t := range s.kept(ctx, uid, feed, twts) {
			k[t.Hash] = true
		}
		keptFor[uid] = k
		return k
	}
	// Those whose Unread list was told of the twts with their timeline's or
	// the pod's: a mention among them isn't one more.
	told := map[int64]bool{}
	if !first {
		views := map[int64][]string{}
		for _, uid := range subs {
			views[uid] = append(views[uid], "timeline")
		}
		if feed.LocalUserID != 0 {
			// The Pod tab: everyone here's twts, for everyone here.
			users, err := s.st.Users(ctx)
			if err != nil {
				s.log.Error("notify", "err", err)
				return
			}
			for _, u := range users {
				if !u.Disabled {
					views[u.ID] = append(views[u.ID], "pod")
				}
			}
		}
		for uid, vs := range views {
			if uid == feed.LocalUserID || muted[uid] {
				continue
			}
			touched[uid] = true
			told[uid] = true
			if n := len(kept(uid)); n > 0 {
				s.hub.Publish(uid, events.Event{Name: api.EventTwtsNew, Data: api.TwtsNew{Count: n, FeedIDs: []int64{feed.ID}, Views: append(vs, "unread")}})
			}
		}
	}
	// Mentions: of a user's feed, or replies to their twts. Those with the
	// app open hear of them live; the others, by push.
	pushes := map[int64][]mentionPush{}
	defer func() {
		for uid, ps := range pushes {
			s.pushMentions(ctx, uid, ps)
		}
	}()
	for _, t := range twts {
		var norms []string
		for _, m := range twtxt.MentionsOf(t.Text) {
			if n := twtxt.NormalizeFeedURL(m.URL); n != "" {
				norms = append(norms, n)
			}
		}
		users, err := s.st.MentionedUsers(ctx, norms)
		if err != nil {
			s.log.Error("notify", "err", err)
			return
		}
		var answered int64 // whose twt this replies to, if theirs is here
		if t.Parent != "" {
			if p, err := s.st.TwtByHash(ctx, t.Parent); err == nil {
				if pf, err := s.st.FeedByID(ctx, p.FeedID); err == nil && pf.LocalUserID != 0 {
					answered = pf.LocalUserID
					users = append(users, pf.LocalUserID)
				}
			}
		}
		seen := map[int64]bool{}
		for _, uid := range users {
			if uid == feed.LocalUserID || seen[uid] || muted[uid] {
				continue
			}
			seen[uid] = true
			touched[uid] = true
			if !kept(uid)[t.Hash] || first {
				continue
			}
			listening, push := s.hub.Listening(uid), s.wantsPush(ctx, uid)
			if !listening && !push {
				continue
			}
			set, err := s.settingsOf(ctx, uid)
			if err != nil {
				continue
			}
			v, err := s.view.Viewer(ctx, uid, set.HideBots)
			if err != nil {
				continue
			}
			tw, err := s.view.Twt(ctx, v, t)
			if err != nil {
				continue
			}
			reply := answered == uid
			if push {
				pushes[uid] = append(pushes[uid], mentionPush{twt: tw, reply: reply})
			}
			if listening {
				vs := []string{"mentions"}
				if !told[uid] {
					vs = append(vs, "unread")
				}
				s.hub.Publish(uid, events.Event{Name: api.EventTwtsNew, Data: api.TwtsNew{Count: 1, FeedIDs: []int64{feed.ID}, Views: vs}})
				s.hub.Publish(uid, events.Event{Name: api.EventMention, Data: api.Mention{Twt: tw, Reply: reply}})
			}
		}
	}
	for uid := range touched {
		s.pushCounts(ctx, uid)
	}
}

// FeedChanged implements pod.Notifier.
func (s *Server) FeedChanged(store.Feed) { s.view.Invalidate() }
