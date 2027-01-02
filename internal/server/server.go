// Package server is the pod's HTTP side: the JSON API under /api, and the
// web client for every other path.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"
	"golang.org/x/sync/singleflight"

	"git.mills.io/fastidious/twtxter-web/internal/api"
	"git.mills.io/fastidious/twtxter-web/internal/config"
	"git.mills.io/fastidious/twtxter-web/internal/events"
	"git.mills.io/fastidious/twtxter-web/internal/netguard"
	"git.mills.io/fastidious/twtxter-web/internal/pod"
	"git.mills.io/fastidious/twtxter-web/internal/preview"
	"git.mills.io/fastidious/twtxter-web/internal/relme"
	"git.mills.io/fastidious/twtxter-web/internal/store"
	"git.mills.io/fastidious/twtxter-web/internal/video"
	"git.mills.io/fastidious/twtxter-web/internal/view"
	"git.mills.io/fastidious/twtxter/imagecache"
)

// Server answers the pod's requests.
type Server struct {
	cfg         *config.Config
	st          *store.Store
	log         *slog.Logger
	version     string
	web         http.Handler
	limits      *limiter
	readLimits  *limiter               // signed-out readers'
	openReading atomic.Bool            // anyone may read the pod signed out
	description atomic.Pointer[string] // the pod's, which its admins write
	wordmark    atomic.Pointer[string] // theirs too, "" for the client's own
	uploadLimit uploadLimits
	importing   sync.Map       // user id: an import is running
	imports     sync.WaitGroup // running imports
	// lookupTXT reads DNS TXT records, to verify custom domains.
	lookupTXT func(ctx context.Context, name string) ([]string, error)
	now       func() time.Time

	hub    *events.Hub
	view   *view.Presenter
	sync   *pod.Pod
	images *imagecache.Cache
	imgKey []byte // signs image proxy URLs
	flight singleflight.Group
	misses misses // images that failed lately

	visits     visits
	guard      *netguard.Guard
	push       pusher
	presence   presence
	webauthn   *webauthn.WebAuthn // nil when the pod has no domain name
	ceremonies ceremonies
	connects   connects       // apps waiting to be approved
	syncEpoch  string         // names this database in sync cursors
	peeking    sync.Map       // normalized feed URL: a peek is running
	background sync.WaitGroup // peeks running
	previews   *previews
	relmes     *relmes // nil when the pod checks no links
	followers  followers

	started   time.Time
	stopOnce  sync.Once
	stopping  chan struct{} // closed on shutdown, ending event streams
	keepalive time.Duration
}

// New returns a server for the pod. web serves the client (webui.Handler).
func New(cfg *config.Config, st *store.Store, log *slog.Logger, version string, web http.Handler) *Server {
	s := &Server{
		cfg:        cfg,
		st:         st,
		log:        log,
		version:    version,
		web:        web,
		limits:     newLimiter(),
		readLimits: newReadLimiter(),
		now:        time.Now,
		started:    time.Now(),
		lookupTXT:  net.DefaultResolver.LookupTXT,
		hub:        events.New(),
		stopping:   make(chan struct{}),
		keepalive:  keepalive,
		visits:     visits{open: map[int64]int{}},
	}
	s.view = view.New(st, s.imageURL)
	s.view.Media = cfg.PublicURL + "/media/"
	s.view.Host = cfg.Public.Host
	s.view.WantPreview = s.wantPreview
	s.view.Stale = s.previewStale
	s.view.Links = s.links

	// Every outgoing connection, to feeds and images alike, stays on the
	// public internet but for what the config allows.
	guard := netguard.New(cfg.Fetch.Private)
	s.guard = guard
	s.webauthn = newWebAuthn(cfg.PublicURL, s.podName())
	s.push.client = &http.Client{Transport: guard.Transport(), Timeout: 20 * time.Second}
	s.push.sem = make(chan struct{}, 4)
	s.followers.init(guard.Transport())
	fetcher := guard.Fetcher(30*time.Second, 4<<20)
	fetcher.Pins = store.Pins{S: st}
	s.sync = pod.New(pod.Config{
		PublicURL: cfg.PublicURL, Contact: cfg.Sync.Contact, Version: version, Interval: cfg.Sync.Interval.Duration,
		FeedsDir: filepath.Join(cfg.DataDir, "feeds"),
		Hook:     pod.Hook{Command: cfg.Publish.Hook, Timeout: cfg.Publish.Timeout.Duration, Env: cfg.Publish.Env},
	}, st, fetcher, s, log)
	s.images = imagecache.New(filepath.Join(cfg.DataDir, "cache", "images"), 8<<20, pod.ClientName+"/"+version)
	s.images.Client = &http.Client{Transport: guard.Transport(), Timeout: 20 * time.Second}
	s.images.Fetcher = fetcher
	if !cfg.Fetch.NoPreviews {
		s.previews = &previews{queue: make(chan string, 256), oEmbed: video.YouTubeOEmbed, f: &preview.Fetcher{
			Client:    &http.Client{Transport: guard.Transport(), Timeout: 20 * time.Second},
			UserAgent: pod.ClientName + "/" + version,
		}}
		s.relmes = &relmes{queue: make(chan string, 256), f: &relme.Fetcher{
			Client:    &http.Client{Transport: guard.Transport(), Timeout: 20 * time.Second},
			UserAgent: pod.ClientName + "/" + version,
		}}
	}
	return s
}

// Prepare readies what serving needs: the key that signs image URLs, and
// a feed for every account.
func (s *Server) Prepare(ctx context.Context) error {
	if err := s.loadImageKey(ctx); err != nil {
		return err
	}
	if err := s.loadPushKeys(ctx); err != nil {
		return err
	}
	if err := s.loadSyncEpoch(ctx); err != nil {
		return err
	}
	if err := s.loadOpenReading(ctx); err != nil {
		return err
	}
	if err := s.loadPodDescription(ctx); err != nil {
		return err
	}
	if err := s.loadWordmark(ctx); err != nil {
		return err
	}
	if err := s.loadArchiving(ctx); err != nil {
		return err
	}
	users, err := s.st.Users(ctx)
	if err != nil {
		return err
	}
	for _, u := range users {
		if _, err := s.ownFeed(ctx, u); err != nil {
			return err
		}
		if err := s.sync.EnsureFeedFile(ctx, u.ID); err != nil {
			return err
		}
		// Domains an admin verified from the command line.
		if err := s.reconcileDomains(ctx, u.ID); err != nil {
			s.log.Warn("custom domains", "user", u.Nick, "err", err)
		}
	}
	return nil
}

// Run fetches feeds, the previews of links in twts and the pages profiles
// link to, until ctx ends.
func (s *Server) Run(ctx context.Context) {
	go s.runPreviews(ctx)
	go s.runRelmes(ctx)
	go s.runFollowers(ctx)
	go s.sweepUploads(ctx)
	go s.pruneImages(ctx)
	s.sync.Run(ctx)
}

// Stop ends the event streams, which would otherwise hold a graceful
// shutdown open: pass it to http.Server.RegisterOnShutdown.
func (s *Server) Stop() { s.stopOnce.Do(func() { close(s.stopping) }) }

// Handler returns the pod's whole HTTP handler.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	// Signed out too.
	mux.HandleFunc("GET /api/session", s.forApps(s.getSession))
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
	s.reading(mux)
	s.uploads(mux)
	s.public(mux)
	s.pushRoutes(mux)
	s.passkeyRoutes(mux)
	s.appRoutes(mux)
	s.syncRoutes(mux)
	s.social(mux)
	s.writes(mux)
	s.domains(mux)
	s.adminRoutes(mux)

	// Public: for feed owners and the pod's pages.
	mux.HandleFunc("GET /whoFollows", s.whoFollows)
	// Avatars and images, for anyone, since public pages show them too:
	// /av fetches only the avatars feeds name, /img only the images whose
	// URL the pod signed when it showed a twt.
	mux.HandleFunc("GET /av/{id}", s.avatar)
	mux.HandleFunc("GET /img", s.image)

	mux.HandleFunc("/api/", s.authed(func(w http.ResponseWriter, r *http.Request) {
		s.problem(w, http.StatusNotFound, "not_found", "No such API", "")
	}))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if s.serveFeedFile(w, r) || s.publicAvatar(w, r) {
			return
		}
		// Only the public pages are for search engines: the app's pages,
		// open to readers too, show replies from feeds that aren't the
		// pod's to republish.
		if !publicPath.MatchString(r.URL.Path) {
			w.Header().Set("X-Robots-Tag", "noindex")
		}
		s.web.ServeHTTP(w, s.withPublicHead(r))
	})

	var h http.Handler = mux
	h = s.withSession(h)
	h = s.withDomains(h)
	h = http.NewCrossOriginProtection().Handler(h)
	h = s.headers(h)
	h = s.withRequest(h)
	return h
}

// The request's state, which the middleware fills in.
type reqState struct {
	ip        netip.Addr
	user      *store.User
	tokenHash []byte     // the session's, when signed in
	app       *store.App // the connected app asking, not a browser
	appsMay   bool       // the route is open to connected apps
}

type ctxKey struct{}

func state(r *http.Request) *reqState {
	if st, ok := r.Context().Value(ctxKey{}).(*reqState); ok {
		return st
	}
	return &reqState{}
}

func viewer(r *http.Request) *store.User { return state(r).user }

// authed answers 401 unless someone is signed in, and 403 to their apps,
// unless the route is forApps.
func (s *Server) authed(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if viewer(r) == nil {
			s.problem(w, http.StatusUnauthorized, "signed_out", "Signed out", "Sign in to continue.")
			return
		}
		if s.appRefused(w, r) {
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
