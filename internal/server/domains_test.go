package server

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"git.mills.io/fastidious/twtxter-web/internal/api"
)

// onHost requests a path as if for another domain pointed at the pod.
func (p *testPod) onHost(host, path string) (int, http.Header, string) {
	p.t.Helper()
	req, _ := http.NewRequest("GET", p.srv.URL+path, nil)
	req.Host = host
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := c.Do(req)
	if err != nil {
		p.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, res.Header, string(b)
}

func (p *testPod) ask(domain string) int {
	p.t.Helper()
	code, _, _ := p.get("/_caddy/ask?domain=" + domain)
	return code
}

// A custom domain serves its owner's feed once a DNS record proves it's
// theirs, and Caddy gets certificates for verified domains only.
func TestDomains(t *testing.T) {
	p, _, _, people := syncPod(t)
	ada, bob := people["ada"], people["bob"]
	txt := map[string][]string{}
	p.s.lookupTXT = func(_ context.Context, name string) ([]string, error) { return txt[name], nil }

	var d api.Domain
	if code, prob := ada.do("POST", "/api/me/domains", api.DomainRequest{Host: "Feed.Example.com."}, &d); code != 201 {
		t.Fatalf("add: %d %v", code, prob)
	}
	if d.Host != "feed.example.com" || d.RecordName != "_twtxter.feed.example.com" || !strings.HasPrefix(d.RecordValue, "twtxter-verify=") || d.FeedURL != "http://feed.example.com/twtxt.txt" {
		t.Fatalf("domain: %+v", d)
	}
	for _, bad := range []api.DomainRequest{{Host: "localhost"}, {Host: "10.0.0.1"}, {Host: "pod.test"}, {Host: "a.example", Path: "/../etc/passwd.txt"}, {Host: "a.example", Path: "/feed.html"}} {
		if code, _ := ada.do("POST", "/api/me/domains", bad, nil); code != 422 {
			t.Errorf("added %+v: %d", bad, code)
		}
	}
	if code, prob := bob.do("POST", "/api/me/domains", api.DomainRequest{Host: "feed.example.com"}, nil); code != 409 {
		t.Errorf("bob took ada's domain: %d %v", code, prob)
	}

	// Unverified: no certificate, no feed.
	if code := p.ask("feed.example.com"); code != 404 {
		t.Errorf("ask before verifying: %d", code)
	}
	// Relayed by the proxy from someone else, it isn't the proxy asking.
	if code, _, _ := p.get("/_caddy/ask?domain=pod.test", "X-Forwarded-For", "203.0.113.9"); code != 403 {
		t.Errorf("ask relayed from elsewhere = %d, want 403", code)
	}
	if code := p.ask("pod.test"); code != 200 {
		t.Errorf("ask for the pod itself: %d", code)
	}
	if code, _, _ := p.onHost("feed.example.com", "/twtxt.txt"); code != http.StatusMisdirectedRequest {
		t.Errorf("unverified domain served: %d", code)
	}
	var v api.Domain
	ada.do("POST", "/api/me/domains/feed.example.com/verify", nil, &v)
	if v.VerifiedAt != 0 || !strings.Contains(v.Error, "No TXT record") {
		t.Errorf("verified with no record: %+v", v)
	}
	if code, _ := bob.do("POST", "/api/me/domains/feed.example.com/verify", nil, nil); code != 404 {
		t.Errorf("bob verified ada's domain: %d", code)
	}

	txt["_twtxter.feed.example.com"] = []string{"something else", d.RecordValue}
	v = api.Domain{}
	ada.do("POST", "/api/me/domains/feed.example.com/verify", nil, &v)
	if v.VerifiedAt == 0 || v.Error != "" {
		t.Fatalf("not verified: %+v", v)
	}
	if code := p.ask("feed.example.com"); code != 200 {
		t.Errorf("ask after verifying: %d", code)
	}
	if code := p.ask("other.example.com"); code != 404 {
		t.Errorf("ask for an unknown domain: %d", code)
	}
	// Only Caddy, from loopback or a trusted proxy, may ask.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/_caddy/ask?domain=feed.example.com", nil)
	req.RemoteAddr = "203.0.113.9:4321"
	p.s.Handler().ServeHTTP(rec, req)
	if rec.Code != 403 {
		t.Errorf("ask from afar: %d", rec.Code)
	}

	// The domain serves the feed, which lists it after its identity, and
	// nothing else: the app stays on the pod.
	code, _, body := p.onHost("feed.example.com", "/twtxt.txt")
	if code != 200 || !strings.Contains(body, "# url = http://pod.test/~ada/twtxt.txt\n# url = http://feed.example.com/twtxt.txt\n") {
		t.Errorf("feed on the domain: %d\n%s", code, body)
	}
	for _, path := range []string{"/", "/api/session", "/login", "/~ada/twtxt.txt"} {
		if code, hdr, _ := p.onHost("feed.example.com", path); code != 301 || hdr.Get("Location") != "http://pod.test/~ada" {
			t.Errorf("%s on the domain: %d %s", path, code, hdr.Get("Location"))
		}
	}

	// Following the domain's address follows ada's feed, and mentioning it
	// mentions ada.
	ref := bob.follow("http://feed.example.com/twtxt.txt")
	if ref.URL != "http://pod.test/~ada/twtxt.txt" {
		t.Errorf("following the domain followed %+v", ref)
	}
	if code, _ := ada.do("POST", "/api/follows", api.FollowRequest{URL: "http://feed.example.com/twtxt.txt"}, nil); code != 422 {
		t.Errorf("ada followed her own domain: %d", code)
	}
	bob.post(api.PostRequest{Text: "Hi @<ada http://feed.example.com/twtxt.txt>"})
	var mentions api.Page[api.Twt]
	ada.do("GET", "/api/mentions", nil, &mentions)
	if len(mentions.Items) == 0 || !strings.HasSuffix(mentions.Items[0].Raw, "Hi @<ada http://feed.example.com/twtxt.txt>") {
		t.Errorf("ada's mentions: %+v", mentions.Items)
	}

	// Removed, the domain leaves the feed.
	if code, _ := ada.do("DELETE", "/api/me/domains/feed.example.com", nil, nil); code != 204 {
		t.Errorf("delete: %d", code)
	}
	if _, body := p.served("ada"); strings.Contains(body, "feed.example.com") {
		t.Errorf("the domain stayed in the feed:\n%s", body)
	}
	if code := p.ask("feed.example.com"); code != 404 {
		t.Errorf("ask after removing: %d", code)
	}
}
