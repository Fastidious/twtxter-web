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

// The pod's wordmark: the word beside the blinking block at the top of the
// web client, which its admins write on the admin page.

// wordmarkKey holds it in pod_kv.
const wordmarkKey = "wordmark"

// maxWordmark is how long it may be, in characters: what the side menu has
// room for.
const maxWordmark = 16

func (s *Server) loadWordmark(ctx context.Context) error {
	v, err := s.st.KV(ctx, wordmarkKey)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	w := string(v)
	s.wordmark.Store(&w)
	return nil
}

// podWordmark is the pod's wordmark, "" for the client's own.
func (s *Server) podWordmark() string {
	if w := s.wordmark.Load(); w != nil {
		return *w
	}
	return ""
}

func (s *Server) setWordmark(w http.ResponseWriter, r *http.Request) {
	var req api.WordmarkRequest
	if !s.decode(w, r, &req) {
		return
	}
	word := strings.Join(strings.Fields(req.Wordmark), " ")
	if utf8.RuneCountInString(word) > maxWordmark {
		s.problemFields(w, http.StatusUnprocessableEntity, "too_long", "Too long", "A wordmark up to 16 characters.",
			map[string]string{"wordmark": "Up to 16 characters."})
		return
	}
	if err := s.st.SetKV(r.Context(), wordmarkKey, []byte(word)); err != nil {
		s.fail(w, r, err)
		return
	}
	s.wordmark.Store(&word)
	s.log.Info("pod wordmark", "by", viewer(r).Nick)
	s.json(w, http.StatusOK, s.pod())
}
