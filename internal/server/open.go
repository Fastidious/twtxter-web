package server

import (
	"context"
	"errors"
	"net/http"
	"time"

	"git.mills.io/fastidious/twtxter-web/internal/api"
	"git.mills.io/fastidious/twtxter-web/internal/store"
)

// Open reading: with the switch on (the admin page's), anyone may read
// the pod signed out. Its timeline is what the people here write, and
// what others write in the conversations they take part in; their feeds'
// pages too. Any conversation the pod has opens by its link, whole, so a
// twt's copied link works for anyone. Everything else, and every write,
// still needs signing in.

// openReadingKey holds the switch in pod_kv: "1" is on.
const openReadingKey = "open_reading"

func (s *Server) loadOpenReading(ctx context.Context) error {
	v, err := s.st.KV(ctx, openReadingKey)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	s.openReading.Store(string(v) == "1")
	return nil
}

// newReadLimiter: signed-out readers get 120 requests at once, then four
// a second, per address. A person reading never meets it; a scraper does.
func newReadLimiter() *limiter { return newLimiterEvery(250*time.Millisecond, 120) }

// readable lets anyone in when the pod is open to readers, within the
// readers' rate limit; else it's authed. Its handler checks what it
// shows anyone (viewer(r) is nil for them).
func (s *Server) readable(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if viewer(r) != nil {
			if !s.appRefused(w, r) {
				h(w, r)
			}
			return
		}
		if !s.openReading.Load() {
			s.problem(w, http.StatusUnauthorized, "signed_out", "Signed out", "Sign in to continue.")
			return
		}
		s.limitedBy(func() *limiter { return s.readLimits }, h)(w, r)
	}
}

// anyoneMayReadTwt tells whether a signed-out reader may see a twt the
// pod has, alone or in its conversation: any but a disabled account's.
// Signed in, they may.
func (s *Server) anyoneMayReadTwt(r *http.Request, t store.Twt) (bool, error) {
	if viewer(r) != nil {
		return true, nil
	}
	f, err := s.st.FeedByID(r.Context(), t.FeedID)
	if err != nil {
		return false, err
	}
	if f.LocalUserID == 0 {
		return true, nil
	}
	return s.anyoneMaySee(r, f)
}

// anyoneMaySee tells whether a signed-out reader may see a feed's page:
// it's the feed of someone on the pod whose account is open.
func (s *Server) anyoneMaySee(r *http.Request, f store.Feed) (bool, error) {
	if viewer(r) != nil {
		return true, nil
	}
	if f.LocalUserID == 0 {
		return false, nil
	}
	u, err := s.st.UserByID(r.Context(), f.LocalUserID)
	if errors.Is(err, store.ErrNotFound) {
		return false, nil
	}
	return err == nil && !u.Disabled, err
}

func (s *Server) setOpenReading(w http.ResponseWriter, r *http.Request) {
	var req api.OpenReadingRequest
	if !s.decode(w, r, &req) {
		return
	}
	v := "0"
	if req.Open {
		v = "1"
	}
	if err := s.st.SetKV(r.Context(), openReadingKey, []byte(v)); err != nil {
		s.fail(w, r, err)
		return
	}
	s.openReading.Store(req.Open)
	s.log.Info("open reading", "on", req.Open, "by", viewer(r).Nick)
	s.json(w, http.StatusOK, s.pod())
}
