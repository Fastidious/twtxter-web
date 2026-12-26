package server

import (
	"context"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"
	"time"

	"git.mills.io/fastidious/twtxter-web/internal/api"
	"git.mills.io/fastidious/twtxter-web/internal/media/mediatest"
)

type bearerTransport string

func (b bearerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+string(b))
	return http.DefaultTransport.RoundTrip(r)
}

// app is a connected app: what it sends carries its token, and no cookie.
func (p *testPod) app(token string) *browser {
	jar, _ := cookiejar.New(nil)
	return &browser{p: p, c: &http.Client{Jar: jar, Transport: bearerTransport(token)}}
}

func (p *testPod) beginConnect(name string) api.ConnectCode {
	p.t.Helper()
	p.s.limits = newLimiter() // one address plays everyone here
	var c api.ConnectCode
	code, prob := p.browser().do("POST", "/api/connect", api.ConnectRequest{Name: name}, &c)
	expect(p.t, "connect", code, prob, 201, "")
	return c
}

func (p *testPod) pollConnect(c api.ConnectCode) (api.Connected, int, api.Problem) {
	var out api.Connected
	code, prob := p.browser().do("POST", "/api/connect/poll", api.ConnectPoll{DeviceCode: c.DeviceCode}, &out)
	return out, code, prob
}

// connect has b approve an app, and returns the app.
func (b *browser) connect(name string) *browser {
	b.p.t.Helper()
	c := b.p.beginConnect(name)
	code, prob := b.do("POST", "/api/connect/"+c.Code, api.ConnectDecision{Approve: true}, nil)
	expect(b.p.t, "approve", code, prob, 204, "")
	got, code, prob := b.p.pollConnect(c)
	expect(b.p.t, "poll", code, prob, 200, "")
	if got.Token == "" {
		b.p.t.Fatalf("connected = %+v", got)
	}
	return b.p.app(got.Token)
}

func (b *browser) apps() []api.App {
	b.p.t.Helper()
	var out []api.App
	code, prob := b.do("GET", "/api/apps", nil, &out)
	expect(b.p.t, "apps", code, prob, 200, "")
	return out
}

func TestConnectApp(t *testing.T) {
	p, _, clk, people := syncPod(t)
	ada, bob := people["ada"], people["bob"]

	c := p.beginConnect("  twtxter on\n laptop\x07 ")
	if c.URL != "http://pod.test/connect?code="+c.Code || len(c.Code) != 9 || c.Interval != 5 || time.UnixMilli(c.ExpiresAt).Sub(clk.now()) != 10*time.Minute {
		t.Fatalf("connect = %+v", c)
	}
	if got, code, _ := p.pollConnect(c); code != 200 || !got.Pending || got.Token != "" {
		t.Fatalf("before approval: %d %+v", code, got)
	}

	// Looking the code up needs signing in; it needn't be typed exactly.
	code, prob := p.browser().do("GET", "/api/connect/"+c.Code, nil, nil)
	expect(t, "signed out look", code, prob, 401, "signed_out")
	var pending api.ConnectPending
	code, prob = ada.do("GET", "/api/connect/"+strings.ToLower(strings.ReplaceAll(c.Code, "-", "")), nil, &pending)
	expect(t, "look", code, prob, 200, "")
	if pending.Name != "twtxter on laptop" || pending.Code != c.Code || pending.IP != "127.0.0.1" {
		t.Errorf("pending = %+v", pending)
	}
	code, prob = ada.do("GET", "/api/connect/AAAA-AAAA", nil, nil)
	expect(t, "unknown code", code, prob, 404, "connect_unknown")

	code, prob = ada.do("POST", "/api/connect/"+c.Code, api.ConnectDecision{Approve: true}, nil)
	expect(t, "approve", code, prob, 204, "")
	code, prob = bob.do("POST", "/api/connect/"+c.Code, api.ConnectDecision{Approve: true}, nil)
	expect(t, "approve again", code, prob, 404, "connect_unknown")

	got, _, _ := p.pollConnect(c)
	if got.Pending || got.Token == "" || got.Nick != "ada" || got.FeedURL != "http://pod.test/~ada/twtxt.txt" {
		t.Fatalf("connected = %+v", got)
	}
	_, code, prob = p.pollConnect(c)
	expect(t, "the token is given once", code, prob, 410, "connect_expired")

	tui := p.app(got.Token)
	if s := tui.session(); s.User == nil || s.User.Nick != "ada" {
		t.Fatalf("app's session = %+v", s)
	}
	apps := ada.apps()
	if len(apps) != 1 || apps[0].Name != "twtxter on laptop" || apps[0].UsedAt == 0 || apps[0].IP != "127.0.0.1" {
		t.Errorf("apps = %+v", apps)
	}
	if n := len(bob.apps()); n != 0 {
		t.Errorf("bob has %d apps", n)
	}

	// Denied, and expired.
	c = p.beginConnect("")
	code, prob = ada.do("POST", "/api/connect/"+c.Code, api.ConnectDecision{}, nil)
	expect(t, "deny", code, prob, 204, "")
	_, code, prob = p.pollConnect(c)
	expect(t, "denied", code, prob, 403, "connect_denied")
	c = p.beginConnect("")
	clk.add(11 * time.Minute)
	_, code, prob = p.pollConnect(c)
	expect(t, "expired", code, prob, 410, "connect_expired")
	code, prob = ada.do("POST", "/api/connect/"+c.Code, api.ConnectDecision{Approve: true}, nil)
	expect(t, "approve too late", code, prob, 404, "connect_unknown")
}

// An app reads and writes as whoever approved it, and no more, even for an
// admin. A route that doesn't say it's for apps isn't.
func TestAppsMayOnlyReadAndWrite(t *testing.T) {
	p, fx, _, people := syncPod(t)
	ada := people["ada"] // an admin
	tui := ada.connect("twtxter")

	for _, r := range []struct{ method, path string }{
		{"PUT", "/api/me/password"}, {"PUT", "/api/me/settings"}, {"GET", "/api/me/invites"}, {"POST", "/api/me/invites"},
		{"GET", "/api/passkeys"}, {"POST", "/api/passkeys/register"}, {"POST", "/api/passkeys"}, {"DELETE", "/api/passkeys/1"},
		{"GET", "/api/admin/users"}, {"PATCH", "/api/admin/users/2"}, {"POST", "/api/admin/users/2/reset"}, {"POST", "/api/admin/certs/x/trust"},
		{"GET", "/api/connect/AAAA-AAAA"}, {"POST", "/api/connect/AAAA-AAAA"}, {"GET", "/api/apps"}, {"DELETE", "/api/apps/1"},
		{"GET", "/api/me/domains"}, {"POST", "/api/me/domains"}, {"POST", "/api/me/import"}, {"PUT", "/api/me/avatar"},
		{"POST", "/api/push/subscriptions"}, {"GET", "/api/feeds/1/card"}, {"GET", "/api/no-such"},
	} {
		p.s.limits = newLimiter()
		code, prob := tui.do(r.method, r.path, nil, nil)
		expect(t, r.method+" "+r.path, code, prob, 403, "app_not_allowed")
	}

	for _, path := range []string{"/api/timeline", "/api/mentions", "/api/bookmarks", "/api/pod", "/api/conversations", "/api/search?q=x",
		"/api/counts", "/api/following", "/api/discover", "/api/mutes", "/api/me/filters", "/api/me/profile"} {
		code, prob := tui.do("GET", path, nil, nil)
		expect(t, "GET "+path, code, prob, 200, "")
	}
	tui.follow(fx.feed("lyse"))
	tw := tui.post(api.PostRequest{Text: "From the terminal."})
	if f, _ := p.served("ada"); len(f.Twts) != 1 || f.Twts[0].Text != "From the terminal." {
		t.Errorf("ada's feed = %+v", f.Twts)
	}
	code, prob := tui.do("DELETE", "/api/twts/"+tw.Hash, nil, nil)
	if code >= 300 {
		t.Errorf("delete: %d %v", code, prob)
	}
}

// An app uploads images for its twts, as the composer does, and only
// attaches those of whoever approved it.
func TestAppsUploadImages(t *testing.T) {
	p, _, _, people := syncPod(t)
	script, other := people["ada"].connect("script"), people["bob"].connect("script")

	var up api.Upload
	code, prob := script.send("POST", "/api/uploads", "lake.jpg", mediatest.Photo(64, 48), &up)
	expect(t, "upload", code, prob, 201, "")
	code, prob = other.do("POST", "/api/twts", api.PostRequest{Text: "Mine now", Images: []api.PostImage{{UploadID: up.ID}}}, nil)
	expect(t, "someone else's upload", code, prob, 422, "bad_images")
	script.post(api.PostRequest{Text: "Morning walk", Images: []api.PostImage{{UploadID: up.ID, Alt: "The lake"}}})
	if _, feed := p.served("ada"); !strings.Contains(feed, "![The lake]("+up.URL+")") {
		t.Errorf("the feed lacks the image:\n%s", feed)
	}

	// The avatar is part of the account, not of a twt.
	code, prob = script.send("PUT", "/api/me/avatar", "me.jpg", mediatest.Photo(64, 64), nil)
	expect(t, "avatar", code, prob, 403, "app_not_allowed")
}

func TestDisconnectApps(t *testing.T) {
	p, _, _, people := syncPod(t)
	ada, bob := people["ada"], people["bob"]
	gone := func(what string, app *browser) {
		t.Helper()
		code, prob := app.do("GET", "/api/session", nil, nil)
		expect(t, what, code, prob, 401, "app_disconnected")
	}

	// From Settings; only one's own.
	one, two := bob.connect("one"), bob.connect("two")
	id := bob.apps()[0].ID
	code, prob := ada.do("DELETE", "/api/apps/"+itoa(id), nil, nil)
	expect(t, "someone else's app", code, prob, 404, "not_found")
	code, prob = bob.do("DELETE", "/api/apps/"+itoa(id), nil, nil)
	expect(t, "disconnect", code, prob, 204, "")
	gone("disconnected", one)

	// By itself; a browser can't by that path.
	code, prob = bob.do("DELETE", "/api/apps/current", nil, nil)
	expect(t, "a browser isn't an app", code, prob, 404, "not_found")
	code, prob = two.do("DELETE", "/api/apps/current", nil, nil)
	expect(t, "disconnect itself", code, prob, 204, "")
	gone("disconnected itself", two)

	// Changing the password, also with the token still to be picked up.
	tui := bob.connect("tui")
	c := p.beginConnect("waiting")
	bob.do("POST", "/api/connect/"+c.Code, api.ConnectDecision{Approve: true}, nil)
	p.s.limits = newLimiter()
	code, prob = bob.do("PUT", "/api/me/password", api.PasswordRequest{Current: "bobs password", New: "bobs new password"}, nil)
	expect(t, "password", code, prob, 204, "")
	gone("after a new password", tui)
	got, _, _ := p.pollConnect(c)
	gone("approved before a new password", p.app(got.Token))
	if s := bob.session(); s.User == nil {
		t.Error("bob's own browser is signed out")
	}

	// A reset.
	tui = bob.connect("tui")
	var link api.ResetLink
	ada.do("POST", "/api/admin/users/"+itoa(p.userID("bob"))+"/reset", nil, &link)
	_, token, _ := strings.Cut(link.URL, "#token=")
	code, prob = p.browser().do("POST", "/api/reset", api.ResetRequest{Token: token, Password: "bobs third password"}, nil)
	expect(t, "reset", code, prob, 200, "")
	gone("after a reset", tui)

	// Disabling the account, for good: enabling it brings no app back.
	bob.do("POST", "/api/login", api.LoginRequest{Nick: "bob", Password: "bobs third password"}, nil)
	tui = bob.connect("tui")
	yes, no := true, false
	ada.do("PATCH", "/api/admin/users/"+itoa(p.userID("bob")), api.AdminUserChange{Disabled: &yes}, nil)
	gone("disabled", tui)
	ada.do("PATCH", "/api/admin/users/"+itoa(p.userID("bob")), api.AdminUserChange{Disabled: &no}, nil)
	gone("enabled again", tui)
}

// A feed reader that sends its own Authorization header still gets feeds.
func TestBearerOnlyForTheAPI(t *testing.T) {
	p, _, _, _ := syncPod(t)
	code, _, _ := p.get("/~ada/twtxt.txt", "Authorization", "Bearer something else")
	if code != 200 {
		t.Errorf("feed with a strange token: %d", code)
	}
	if n, err := p.st.PruneApps(context.Background()); err != nil || n != 0 {
		t.Errorf("prune: %d %v", n, err)
	}
}
