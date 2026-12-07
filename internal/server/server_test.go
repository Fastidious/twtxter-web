package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"

	"git.mills.io/fastidious/twtxter-web/internal/api"
	"git.mills.io/fastidious/twtxter-web/internal/auth"
	"git.mills.io/fastidious/twtxter-web/internal/config"
	"git.mills.io/fastidious/twtxter-web/internal/store"
	"git.mills.io/fastidious/twtxter-web/internal/webui"
	"git.mills.io/fastidious/twtxter/avatar"
)

func init() {
	// Cheap hashes: the tests make dozens.
	auth.Default = auth.Params{Memory: 1024, Time: 1, Threads: 1}
}

type testPod struct {
	t   *testing.T
	dir string
	st  *store.Store
	srv *httptest.Server
	s   *Server
}

func newPod(t *testing.T, dir string, opts ...func(*config.Config)) *testPod {
	t.Helper()
	cfg := &config.Config{PublicURL: "http://pod.test", DataDir: dir}
	for _, o := range opts {
		o(cfg)
	}
	if err := cfg.Finish(); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	// The web client's page, with what the pod adds to its head.
	web := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h, status := webui.HeadOf(r)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, "<!doctype html><head>"+h+"</head>app")
	})
	var logTo io.Writer = io.Discard
	if os.Getenv("POD_TEST_LOG") != "" {
		logTo = os.Stderr
	}
	s := New(cfg, st, slog.New(slog.NewTextHandler(logTo, nil)), "test", web)
	if err := s.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	p := &testPod{t: t, dir: dir, st: st, s: s, srv: httptest.NewServer(s.Handler())}
	t.Cleanup(p.close)
	return p
}

func (p *testPod) close() {
	p.srv.Close()
	p.st.Close()
}

// browser is one person's cookie jar.
type browser struct {
	p *testPod
	c *http.Client
}

func (p *testPod) browser() *browser {
	jar, _ := cookiejar.New(nil)
	return &browser{p: p, c: &http.Client{Jar: jar}}
}

// do sends a JSON request, decoding the answer into out if given, and
// returns the status and the problem code, if any.
func (b *browser) do(method, path string, body any, out any, hdr ...string) (int, api.Problem) {
	b.p.t.Helper()
	var rd io.Reader
	if body != nil {
		j, _ := json.Marshal(body)
		rd = bytes.NewReader(j)
	}
	req, _ := http.NewRequest(method, b.p.srv.URL+path, rd)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	res, err := b.c.Do(req)
	if err != nil {
		b.p.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	var prob api.Problem
	if res.StatusCode >= 400 {
		_ = json.Unmarshal(raw, &prob)
	} else if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			b.p.t.Fatalf("%s %s: %v: %s", method, path, err, raw)
		}
	}
	return res.StatusCode, prob
}

func (b *browser) session() api.Session {
	b.p.t.Helper()
	var s api.Session
	if code, prob := b.do("GET", "/api/session", nil, &s); code != 200 {
		b.p.t.Fatalf("session: %d %v", code, prob)
	}
	return s
}

func (p *testPod) setupToken() string {
	token, hash := auth.NewToken()
	if err := p.st.SetKV(context.Background(), store.SetupTokenKey, hash); err != nil {
		p.t.Fatal(err)
	}
	return token
}

func expect(t *testing.T, what string, code int, prob api.Problem, wantCode int, wantProblem string) {
	t.Helper()
	if code != wantCode || prob.Code != wantProblem {
		t.Fatalf("%s: got %d %q (%s), want %d %q", what, code, prob.Code, prob.Detail, wantCode, wantProblem)
	}
}

func TestAccounts(t *testing.T) {
	dir := t.TempDir()
	p := newPod(t, dir)
	ada := p.browser()

	if s := ada.session(); !s.SetupNeeded || s.User != nil || s.Pod.URL != "http://pod.test" {
		t.Fatalf("fresh pod session = %+v", s)
	}
	code, prob := ada.do("GET", "/api/timeline", nil, nil)
	expect(t, "signed out read", code, prob, 401, "signed_out")

	// Setup: the token is checked, then spent.
	token := p.setupToken()
	code, prob = ada.do("POST", "/api/setup", api.SetupRequest{Token: "nope", Nick: "ada", Password: "correct horse"}, nil)
	expect(t, "setup with a wrong token", code, prob, 403, "bad_token")
	code, prob = ada.do("POST", "/api/setup", api.SetupRequest{Token: token, Nick: "a", Password: "short"}, nil)
	expect(t, "setup with a bad nick and password", code, prob, 422, "invalid")
	if prob.Fields["nick"] == "" || prob.Fields["password"] == "" {
		t.Errorf("setup 422 fields = %v", prob.Fields)
	}
	var s api.Session
	code, prob = ada.do("POST", "/api/setup", api.SetupRequest{Token: token, Nick: "Ada", Password: "correct horse"}, &s)
	expect(t, "setup", code, prob, 200, "")
	if s.User == nil || s.User.Nick != "ada" || !s.User.IsAdmin || s.User.InviteQuota != -1 {
		t.Fatalf("setup session user = %+v", s.User)
	}
	if s.User.Feed.URL != "http://pod.test/~ada/twtxt.txt" || s.User.Feed.ColorSeed != avatar.Seed(s.User.Feed.URL) {
		t.Errorf("own feed = %+v", s.User.Feed)
	}
	code, prob = p.browser().do("POST", "/api/setup", api.SetupRequest{Token: token, Nick: "eve", Password: "correct horse"}, nil)
	expect(t, "setup again", code, prob, 409, "setup_done")

	p.s.limits = newLimiter() // one address plays everyone here
	// Ada invites Bob.
	var inv api.Invite
	code, prob = ada.do("POST", "/api/me/invites", nil, &inv)
	expect(t, "invite", code, prob, 201, "")
	if !strings.HasPrefix(inv.URL, "http://pod.test/join/") || inv.Status != "open" {
		t.Fatalf("invite = %+v", inv)
	}
	invCode := strings.TrimPrefix(inv.URL, "http://pod.test/join/")

	bob := p.browser()
	var info api.InviteInfo
	code, prob = bob.do("GET", "/api/invites/"+invCode, nil, &info)
	expect(t, "invite info", code, prob, 200, "")
	if info.Inviter != "ada" {
		t.Errorf("inviter = %q", info.Inviter)
	}
	code, prob = bob.do("GET", "/api/invites/wrongcode", nil, nil)
	expect(t, "unknown invite", code, prob, 404, "invite_invalid")
	code, prob = bob.do("POST", "/api/join", api.JoinRequest{Code: invCode, Nick: "ada", Password: "bobs password"}, nil)
	expect(t, "join with a taken nick", code, prob, 409, "nick_taken")
	code, prob = bob.do("POST", "/api/join", api.JoinRequest{Code: invCode, Nick: "bob", Password: "bobs password"}, &s)
	expect(t, "join", code, prob, 200, "")
	if s.User == nil || s.User.Nick != "bob" || s.User.IsAdmin || s.User.InviteQuota != 0 {
		t.Fatalf("joined session user = %+v", s.User)
	}
	code, prob = p.browser().do("POST", "/api/join", api.JoinRequest{Code: invCode, Nick: "carol", Password: "carols password"}, nil)
	expect(t, "join with a used invite", code, prob, 410, "invite_used")

	var invs api.Invites
	ada.do("GET", "/api/me/invites", nil, &invs)
	if len(invs.Items) != 1 || invs.Items[0].Status != "used" || invs.Items[0].UsedBy != "bob" || invs.Left != -1 {
		t.Errorf("ada's invites = %+v", invs)
	}

	// Bob has no invites, until an admin gives him one; withdrawing it
	// gives it back.
	code, prob = bob.do("POST", "/api/me/invites", nil, nil)
	expect(t, "invite without quota", code, prob, 403, "no_invites")
	bobUser, _ := p.st.UserByNick(context.Background(), "bob")
	_ = p.st.SetInviteQuota(context.Background(), bobUser.ID, 1)
	code, prob = bob.do("POST", "/api/me/invites", nil, &inv)
	expect(t, "invite with quota", code, prob, 201, "")
	code, prob = bob.do("DELETE", "/api/me/invites/"+itoa(inv.ID), nil, nil)
	expect(t, "withdraw", code, prob, 204, "")
	if s := bob.session(); s.User.InviteQuota != 1 {
		t.Errorf("quota after withdrawing = %d, want 1", s.User.InviteQuota)
	}
	code, prob = p.browser().do("GET", "/api/invites/"+strings.TrimPrefix(inv.URL, "http://pod.test/join/"), nil, nil)
	expect(t, "withdrawn invite", code, prob, 410, "invite_revoked")

	p.s.limits = newLimiter() // one address plays everyone here
	// Signing out and in.
	code, prob = bob.do("POST", "/api/logout", nil, nil)
	expect(t, "logout", code, prob, 204, "")
	if s := bob.session(); s.User != nil || s.SetupNeeded {
		t.Fatalf("after logout: %+v", s)
	}
	code, prob = bob.do("POST", "/api/login", api.LoginRequest{Nick: "bob", Password: "wrong password"}, nil)
	expect(t, "login with a wrong password", code, prob, 401, "bad_credentials")
	code, prob = bob.do("POST", "/api/login", api.LoginRequest{Nick: "nobody", Password: "wrong password"}, nil)
	expect(t, "login with an unknown nick", code, prob, 401, "bad_credentials")
	code, prob = bob.do("POST", "/api/login", api.LoginRequest{Nick: " BOB ", Password: "bobs password"}, &s)
	expect(t, "login", code, prob, 200, "")

	// Settings: a partial change keeps the rest.
	var set api.Settings
	code, prob = bob.do("PUT", "/api/me/settings", map[string]any{"theme": "gruvbox"}, &set)
	expect(t, "settings", code, prob, 200, "")
	if set.Theme != "gruvbox" || set.Mode != DefaultSettings.Mode {
		t.Errorf("settings = %+v", set)
	}
	code, prob = bob.do("PUT", "/api/me/settings", map[string]any{"mode": "sepia"}, nil)
	expect(t, "bad setting", code, prob, 422, "invalid")
	if s := bob.session(); s.Settings.Theme != "gruvbox" {
		t.Errorf("stored theme = %q", s.Settings.Theme)
	}

	p.s.limits = newLimiter() // one address plays everyone here
	// A new password signs out Bob's other sessions, not this one.
	other := p.browser()
	other.do("POST", "/api/login", api.LoginRequest{Nick: "bob", Password: "bobs password"}, nil)
	code, prob = bob.do("PUT", "/api/me/password", api.PasswordRequest{Current: "wrong", New: "a new long password"}, nil)
	expect(t, "password with a wrong current one", code, prob, 403, "bad_credentials")
	code, prob = bob.do("PUT", "/api/me/password", api.PasswordRequest{Current: "bobs password", New: "a new long password"}, nil)
	expect(t, "password", code, prob, 204, "")
	if bob.session().User == nil {
		t.Error("changing the password signed out this session")
	}
	if other.session().User != nil {
		t.Error("changing the password left another session signed in")
	}

	// Sessions survive a restart.
	p.close()
	p2 := newPod(t, dir)
	ada.p, bob.p = p2, p2
	if s := ada.session(); s.User == nil || s.User.Nick != "ada" {
		t.Fatalf("after restart: %+v", s.User)
	}
}

func TestCrossOriginAndJSONOnly(t *testing.T) {
	p := newPod(t, t.TempDir())
	b := p.browser()
	code, prob := b.do("POST", "/api/login", api.LoginRequest{Nick: "x", Password: "y"}, nil, "Origin", "https://evil.example", "Sec-Fetch-Site", "cross-site")
	if code != http.StatusForbidden {
		t.Errorf("cross-site POST: %d %v, want 403", code, prob)
	}
	req, _ := http.NewRequest("POST", p.srv.URL+"/api/login", strings.NewReader("nick=x&password=y"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusUnsupportedMediaType {
		t.Errorf("form POST: %d, want 415", res.StatusCode)
	}
}

func TestRateLimit(t *testing.T) {
	p := newPod(t, t.TempDir())
	b := p.browser()
	var last int
	var prob api.Problem
	for range 12 {
		last, prob = b.do("POST", "/api/login", api.LoginRequest{Nick: "x", Password: "y"}, nil)
	}
	if last != http.StatusTooManyRequests || prob.Code != "rate_limited" {
		t.Errorf("12th try: %d %q, want 429 rate_limited", last, prob.Code)
	}
}

func TestHeaders(t *testing.T) {
	p := newPod(t, t.TempDir())
	res, err := http.Get(p.srv.URL + "/some/page")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	// Frames come from YouTube's cookieless player and nowhere else.
	if csp := res.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "script-src 'self'") ||
		!strings.Contains(csp, "frame-src https://www.youtube-nocookie.com;") {
		t.Errorf("page CSP = %q", csp)
	}
	if res.Header.Get("X-Content-Type-Options") != "nosniff" || res.Header.Get("X-Frame-Options") != "DENY" {
		t.Errorf("headers = %v", res.Header)
	}
}

func TestClientIP(t *testing.T) {
	cfg := &config.Config{PublicURL: "https://pod.test", TrustedProxies: []string{"10.0.0.0/8"}}
	if err := cfg.Finish(); err != nil {
		t.Fatal(err)
	}
	s := &Server{cfg: cfg}
	for _, tc := range []struct{ remote, xff, want string }{
		{"203.0.113.9:5555", "", "203.0.113.9"},
		{"203.0.113.9:5555", "1.2.3.4", "203.0.113.9"},        // not a proxy: ignore its header
		{"10.0.0.2:5555", "1.2.3.4", "1.2.3.4"},               // the proxy says who
		{"10.0.0.2:5555", "6.6.6.6, 1.2.3.4", "1.2.3.4"},      // the nearest untrusted hop, not a forged first one
		{"10.0.0.2:5555", "1.2.3.4, 10.0.0.7", "1.2.3.4"},     // through two proxies
		{"[::ffff:10.0.0.2]:1", "2001:db8::5", "2001:db8::5"}, // mapped proxy address, IPv6 client
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = tc.remote
		if tc.xff != "" {
			r.Header.Set("X-Forwarded-For", tc.xff)
		}
		if got := s.clientIP(r).String(); got != tc.want {
			t.Errorf("remote %s, XFF %q: %s, want %s", tc.remote, tc.xff, got, tc.want)
		}
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }
