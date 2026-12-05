package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"git.mills.io/fastidious/twtxter-web/internal/api"
)

// reads registers the views. Until the pod follows feeds (M3) there's
// nothing in them, which is also the truth for a new account: each answers
// with an empty list, so the client shows its empty states.
func (s *Server) reads(mux *http.ServeMux) {
	emptyTwts := func(w http.ResponseWriter, r *http.Request) {
		s.json(w, http.StatusOK, api.Page[api.Twt]{Items: []api.Twt{}})
	}
	for _, view := range []string{"timeline", "mentions", "pod", "bookmarks", "search"} {
		mux.HandleFunc("GET /api/"+view, s.authed(emptyTwts))
	}
	mux.HandleFunc("GET /api/conversations", s.authed(func(w http.ResponseWriter, r *http.Request) {
		s.json(w, http.StatusOK, api.Page[api.Conversation]{Items: []api.Conversation{}})
	}))
	mux.HandleFunc("GET /api/counts", s.authed(func(w http.ResponseWriter, r *http.Request) {
		s.json(w, http.StatusOK, api.Counts{})
	}))
	mux.HandleFunc("GET /api/following", s.authed(func(w http.ResponseWriter, r *http.Request) {
		s.json(w, http.StatusOK, []api.FollowItem{})
	}))
	mux.HandleFunc("GET /api/discover", s.authed(func(w http.ResponseWriter, r *http.Request) {
		s.json(w, http.StatusOK, []api.Suggestion{})
	}))
	mux.HandleFunc("GET /api/nicks", s.authed(func(w http.ResponseWriter, r *http.Request) {
		s.json(w, http.StatusOK, []api.FeedRef{})
	}))
	mux.HandleFunc("GET /api/events", s.authed(s.events))
}

// keepalive is how often an idle event stream sends a comment, so proxies
// don't time it out.
const keepalive = 25 * time.Second

// events is the live event stream (SSE). For now it says the counts once
// and keeps the connection open; M3 sends twts as they arrive.
func (s *Server) events(w http.ResponseWriter, r *http.Request) {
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
	if err := send("counts", api.Counts{}); err != nil {
		return
	}
	t := time.NewTicker(keepalive)
	defer t.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-s.stopping:
			return
		case <-t.C:
			if _, err := fmt.Fprint(w, ": keepalive\n\n"); err != nil {
				return
			}
			if err := rc.Flush(); err != nil {
				return
			}
		}
	}
}
