// Package server is the pod's HTTP side: the JSON API under /api, and the
// web client for every other path.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"hash/fnv"
	"log/slog"
	"mime"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"git.mills.io/fastidious/twtxter-web/internal/api"
	"git.mills.io/fastidious/twtxter-web/internal/config"
	"git.mills.io/fastidious/twtxter-web/internal/store"
)

// Server answers the pod's requests.
type Server struct {
	cfg     *config.Config
	st      *store.Store
	log     *slog.Logger
	version string
	web     http.Handler
	limits  *limiter
	now     func() time.Time

	stopOnce sync.Once
	stopping chan struct{} // closed on shutdown, ending event streams
}

// New returns a server for the pod. web serves the client (webui.Handler).
func New(cfg *config.Config, st *store.Store, log *slog.Logger, version string, web http.Handler) *Server {
	return &Server{
		cfg:      cfg,
		st:       st,
		log:      log,
		version:  version,
		web:      web,
		limits:   newLimiter(),
		now:      time.Now,
		stopping: make(chan struct{}),
	}
}

// Stop ends the event streams, which would otherwise hold a graceful
// shutdown open: pass it to http.Server.RegisterOnShutdown.
func (s *Server) Stop() { s.stopOnce.Do(func() { close(s.stopping) }) }

// Handler returns the pod's whole HTTP handler.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	// Signed out too.
	mux.HandleFunc("GET /api/session", s.getSession)
	mux.HandleFunc("POST /api/setup", s.limited(s.setup))
	mux.HandleFunc("POST /api/login", s.limited(s.login))
	mux.HandleFunc("POST /api/logout", s.logout)
	mux.HandleFunc("GET /api/invites/{code}", s.limited(s.inviteInfo))
	mux.HandleFunc("POST /api/join", s.limited(s.join))

	// The viewer's account.
	mux.HandleFunc("PUT /api/me/settings", s.authed(s.putSettings))
	mux.HandleFunc("PUT /api/me/password", s.authed(s.limited(s.putPassword)))
	mux.HandleFunc("GET /api/me/invites", s.authed(s.listInvites))
	mux.HandleFunc("POST /api/me/invites", s.authed(s.createInvite))
	mux.HandleFunc("DELETE /api/me/invites/{id}", s.authed(s.revokeInvite))

	s.reads(mux)

	mux.HandleFunc("/api/", s.authed(func(w http.ResponseWriter, r *http.Request) {
		s.problem(w, http.StatusNotFound, "not_found", "No such API", "")
	}))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		s.web.ServeHTTP(w, r)
	})

	var h http.Handler = mux
	h = s.withSession(h)
	h = http.NewCrossOriginProtection().Handler(h)
	h = s.headers(h)
	h = s.withRequest(h)
	return h
}

// The request's state, which the middleware fills in.
type reqState struct {
	ip        netip.Addr
	user      *store.User
	tokenHash []byte // the session's, when signed in
}

type ctxKey struct{}

func state(r *http.Request) *reqState {
	if st, ok := r.Context().Value(ctxKey{}).(*reqState); ok {
		return st
	}
	return &reqState{}
}

func viewer(r *http.Request) *store.User { return state(r).user }

// authed answers 401 unless someone is signed in.
func (s *Server) authed(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if viewer(r) == nil {
			s.problem(w, http.StatusUnauthorized, "signed_out", "Signed out", "Sign in to continue.")
			return
		}
		h(w, r)
	}
}

// JSON.

const maxBody = 64 << 10

// decode reads a JSON body into v. Requiring the JSON content type is half
// of the CSRF defense: a form on another site can't send it without a
// preflight (the other half is http.CrossOriginProtection).
func (s *Server) decode(w http.ResponseWriter, r *http.Request, v any) bool {
	mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mt != "application/json" {
		s.problem(w, http.StatusUnsupportedMediaType, "json_only", "JSON only", "Send the request as application/json.")
		return false
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	if err := dec.Decode(v); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			s.problem(w, http.StatusRequestEntityTooLarge, "too_large", "Request too large", "")
		} else {
			s.problem(w, http.StatusBadRequest, "bad_json", "Malformed JSON", err.Error())
		}
		return false
	}
	return true
}

func (s *Server) json(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		s.log.Debug("writing response", "err", err)
	}
}

// problem answers with an RFC 9457 problem. detail is a sentence the web
// client can show as it is.
func (s *Server) problem(w http.ResponseWriter, status int, code, title, detail string) {
	s.problemFields(w, status, code, title, detail, nil)
}

func (s *Server) problemFields(w http.ResponseWriter, status int, code, title, detail string, fields map[string]string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(api.Problem{Type: "about:blank", Title: title, Status: status, Detail: detail, Code: code, Fields: fields})
}

// fail answers 500 for an error that isn't the client's, and logs it.
func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, context.Canceled) {
		return
	}
	s.log.Error("request failed", "method", r.Method, "path", r.URL.Path, "err", err)
	s.problem(w, http.StatusInternalServerError, "internal", "Something went wrong", "Something went wrong on the pod. Try again in a moment.")
}

// Feeds.

// feedURL is where the pod serves a user's feed.
func (s *Server) feedURL(nick string) string { return s.cfg.PublicURL + "/~" + nick + "/twtxt.txt" }

// colorSeed is fnv32a of the lower-cased URL without its trailing slash,
// as the web client computes it (lib/authorColor.ts).
func colorSeed(url string) uint32 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(strings.ToLower(strings.TrimSuffix(url, "/"))))
	return h.Sum32()
}
