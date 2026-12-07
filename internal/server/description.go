package server

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"git.mills.io/fastidious/twtxter-web/internal/api"
	"git.mills.io/fastidious/twtxter-web/internal/store"
)

// The pod's description: a line its admins write about it on the admin
// page. Its own pages unfurl with it, in chat apps and in link cards.

// podDescriptionKey holds it in pod_kv.
const podDescriptionKey = "pod_description"

// maxPodDescription is how long it may be, in characters: what an unfurl
// shows of a description.
const maxPodDescription = 300

func (s *Server) loadPodDescription(ctx context.Context) error {
	v, err := s.st.KV(ctx, podDescriptionKey)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	d := string(v)
	s.description.Store(&d)
	return nil
}

// podDescription is the pod's description, "" for none.
func (s *Server) podDescription() string {
	if d := s.description.Load(); d != nil {
		return *d
	}
	return ""
}

func (s *Server) setPodDescription(w http.ResponseWriter, r *http.Request) {
	var req api.PodDescriptionRequest
	if !s.decode(w, r, &req) {
		return
	}
	d := strings.Join(strings.Fields(req.Description), " ")
	if utf8.RuneCountInString(d) > maxPodDescription {
		s.problemFields(w, http.StatusUnprocessableEntity, "too_long", "Too long", "A description up to 300 characters.",
			map[string]string{"description": "Up to 300 characters."})
		return
	}
	if err := s.st.SetKV(r.Context(), podDescriptionKey, []byte(d)); err != nil {
		s.fail(w, r, err)
		return
	}
	s.description.Store(&d)
	s.log.Info("pod description", "by", viewer(r).Nick)
	s.json(w, http.StatusOK, s.pod())
}
