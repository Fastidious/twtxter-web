package server

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"git.mills.io/fastidious/twtxter-web/internal/api"
	"git.mills.io/fastidious/twtxter-web/internal/auth"
	"git.mills.io/fastidious/twtxter-web/internal/store"
)

// Connected apps. An app asks to connect and shows a code; someone signed
// in on the web compares it and approves; the app, which kept asking,
// gets a token of its own. The password never leaves the browser.

func (s *Server) appRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/connect", s.limited(s.beginConnect))
	// Not within the sign-in limits: a device code can't be guessed, and an
	// app waiting would use up the tries of the person signing in.
	mux.HandleFunc("POST /api/connect/poll", s.limitedBy(func() *limiter { return s.readLimits }, s.pollConnect))
	mux.HandleFunc("GET /api/connect/{code}", s.authed(s.limited(s.pendingConnect)))
	mux.HandleFunc("POST /api/connect/{code}", s.authed(s.limited(s.decideConnect)))
	mux.HandleFunc("GET /api/apps", s.authed(s.listApps))
	mux.HandleFunc("DELETE /api/apps/{id}", s.authed(s.deleteApp))
	mux.HandleFunc("DELETE /api/apps/current", s.forApps(s.authed(s.disconnectSelf)))
}

// connects are the apps waiting to be connected, by the hash of their
// device code.
type connects struct {
	mu sync.Mutex
	m  map[string]*connect
}

type connect struct {
	code    string // the short one, shown to the person
	name    string
	ip      string
	expires time.Time
	denied  bool
	// Approved: what the app is answered, once.
	token, nick, feedURL string
}

const (
	connectTTL      = 10 * time.Minute
	connectInterval = 5 * time.Second
	maxConnects     = 1024
)

func (c *connects) put(device string, cn *connect, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[string]*connect{}
	}
	for k, v := range c.m {
		if now.After(v.expires) {
			delete(c.m, k)
		}
	}
	// Bounded however many ask: one goes, at random.
	for k := range c.m {
		if len(c.m) < maxConnects {
			break
		}
		delete(c.m, k)
	}
	c.m[string(auth.HashToken(device))] = cn
}

// poll answers the app holding a device code: what became of its request,
// and whether there is one. An answer is given once.
func (c *connects) poll(device string, now time.Time) (connect, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	k := string(auth.HashToken(device))
	cn := c.m[k]
	if cn == nil || now.After(cn.expires) {
		delete(c.m, k)
		return connect{}, false
	}
	if cn.denied || cn.token != "" {
		delete(c.m, k)
	}
	return *cn, true
}

// waiting is the undecided request with a short code.
func (c *connects) waiting(code string, now time.Time) (connect, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if cn := c.find(code, now); cn != nil {
		return *cn, true
	}
	return connect{}, false
}

func (c *connects) find(code string, now time.Time) *connect {
	for _, cn := range c.m {
		if cn.code == code && !cn.denied && cn.token == "" && now.Before(cn.expires) {
			return cn
		}
	}
	return nil
}

// decide settles a request, if it still waits for an answer.
func (c *connects) decide(code string, now time.Time, f func(*connect)) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	cn := c.find(code, now)
	if cn == nil {
		return false
	}
	f(cn)
	return true
}

// appName is what an app calls itself, fit to show.
func appName(name string) string {
	name = strings.Join(strings.FieldsFunc(name, func(r rune) bool { return unicode.IsSpace(r) || !unicode.IsPrint(r) }), " ")
	if rs := []rune(name); len(rs) > 60 {
		name = strings.TrimSpace(string(rs[:60])) + "…"
	}
	if name == "" {
		return "An app"
	}
	return name
}

func (s *Server) beginConnect(w http.ResponseWriter, r *http.Request) {
	var req api.ConnectRequest
	if !s.decode(w, r, &req) {
		return
	}
	now := s.now()
	device, _ := auth.NewToken()
	cn := &connect{code: auth.NewUserCode(), name: appName(req.Name), ip: state(r).ip.String(), expires: now.Add(connectTTL)}
	s.connects.put(device, cn, now)
	s.json(w, http.StatusCreated, api.ConnectCode{
		DeviceCode: device, Code: cn.code, URL: s.cfg.PublicURL + "/connect?code=" + url.QueryEscape(cn.code),
		ExpiresAt: cn.expires.UnixMilli(), Interval: int(connectInterval / time.Second),
	})
}

func (s *Server) pollConnect(w http.ResponseWriter, r *http.Request) {
	var req api.ConnectPoll
	if !s.decode(w, r, &req) {
		return
	}
	cn, ok := s.connects.poll(req.DeviceCode, s.now())
	switch {
	case !ok:
		s.problem(w, http.StatusGone, "connect_expired", "Code expired", "That took too long. Connect again for a new code.")
	case cn.denied:
		s.problem(w, http.StatusForbidden, "connect_denied", "Not approved", "The request was denied on the pod.")
	case cn.token == "":
		s.json(w, http.StatusOK, api.Connected{Pending: true})
	default:
		s.json(w, http.StatusOK, api.Connected{Token: cn.token, Nick: cn.nick, FeedURL: cn.feedURL})
	}
}

func (s *Server) noSuchConnect(w http.ResponseWriter) {
	s.problem(w, http.StatusNotFound, "connect_unknown", "No app is waiting with that code",
		"Check the code, or start again in the app: codes last ten minutes and work once.")
}

func (s *Server) pendingConnect(w http.ResponseWriter, r *http.Request) {
	cn, ok := s.connects.waiting(auth.CleanUserCode(r.PathValue("code")), s.now())
	if !ok {
		s.noSuchConnect(w)
		return
	}
	s.json(w, http.StatusOK, api.ConnectPending{Code: cn.code, Name: cn.name, IP: cn.ip, ExpiresAt: cn.expires.UnixMilli()})
}

func (s *Server) decideConnect(w http.ResponseWriter, r *http.Request) {
	var req api.ConnectDecision
	if !s.decode(w, r, &req) {
		return
	}
	code := auth.CleanUserCode(r.PathValue("code"))
	if !req.Approve {
		if !s.connects.decide(code, s.now(), func(cn *connect) { cn.denied = true }) {
			s.noSuchConnect(w)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	cn, ok := s.connects.waiting(code, s.now())
	if !ok {
		s.noSuchConnect(w)
		return
	}
	u := viewer(r)
	own, err := s.ownFeed(r.Context(), *u)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	// The token works from now on, not from when the app picks it up: so
	// changing the password in between disconnects it too.
	token, hash := auth.NewToken()
	app, err := s.st.CreateApp(r.Context(), u.ID, hash, cn.name, cn.ip)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if !s.connects.decide(code, s.now(), func(cn *connect) { cn.token, cn.nick, cn.feedURL = token, u.Nick, own.URL }) {
		_ = s.st.DeleteApp(r.Context(), u.ID, app.ID) // decided in another tab meanwhile
		s.noSuchConnect(w)
		return
	}
	s.log.Info("app connected", "user", u.Nick, "app", cn.name)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) listApps(w http.ResponseWriter, r *http.Request) {
	apps, err := s.st.Apps(r.Context(), viewer(r).ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := []api.App{}
	for _, a := range apps {
		out = append(out, api.App{ID: a.ID, Name: a.Name, CreatedAt: unixMS(a.CreatedAt), UsedAt: unixMS(a.UsedAt), IP: a.IP})
	}
	s.json(w, http.StatusOK, out)
}

func (s *Server) deleteApp(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err == nil {
		err = s.st.DeleteApp(r.Context(), viewer(r).ID, id)
	}
	if err != nil && (errors.Is(err, store.ErrNotFound) || errors.Is(err, strconv.ErrSyntax) || errors.Is(err, strconv.ErrRange)) {
		s.problem(w, http.StatusNotFound, "not_found", "No such app", "")
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) disconnectSelf(w http.ResponseWriter, r *http.Request) {
	app := state(r).app
	if app == nil {
		s.problem(w, http.StatusNotFound, "not_found", "No such app", "Only an app can disconnect itself.")
		return
	}
	if err := s.st.DeleteApp(r.Context(), app.UserID, app.ID); err != nil && !errors.Is(err, store.ErrNotFound) {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Requests from apps.

// How often an app's use is written down, at most.
const touchAppEvery = 10 * time.Minute

// bearer is the token a request to the API carries, if any.
func bearer(r *http.Request) (string, bool) {
	if !strings.HasPrefix(r.URL.Path, "/api/") {
		return "", false
	}
	scheme, token, ok := strings.Cut(r.Header.Get("Authorization"), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	return strings.TrimSpace(token), true
}

// withApp serves a request carrying an app's token, as whoever approved
// the app. Any cookie it has doesn't count.
func (s *Server) withApp(next http.Handler, token string, w http.ResponseWriter, r *http.Request) {
	u, app, err := s.st.AppUser(r.Context(), auth.HashToken(token))
	if errors.Is(err, store.ErrNotFound) {
		s.problem(w, http.StatusUnauthorized, "app_disconnected", "Disconnected", "This app isn't connected to the pod any more. Connect it again.")
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	st := state(r)
	st.user, st.app = &u, &app
	s.touchApp(r, &app)
	next.ServeHTTP(w, r)
}

func (s *Server) touchApp(r *http.Request, app *store.App) {
	if now := s.now(); now.Sub(app.UsedAt) > touchAppEvery {
		_ = s.st.TouchApp(r.Context(), app.ID, state(r).ip.String())
		app.UsedAt = now
	}
}

// forApps opens a route to connected apps. Without it, authed turns them
// away, so a route added later is closed to them until someone decides.
func (s *Server) forApps(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		state(r).appsMay = true
		h(w, r)
	}
}

// appRefused answers 403 if an app asked for what apps can't do.
func (s *Server) appRefused(w http.ResponseWriter, r *http.Request) bool {
	st := state(r)
	if st.app == nil || st.appsMay {
		return false
	}
	s.problem(w, http.StatusForbidden, "app_not_allowed", "Not for apps", "Apps can't do that. Use the pod in a browser.")
	return true
}
