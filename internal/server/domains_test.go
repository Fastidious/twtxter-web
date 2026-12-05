package server

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"git.mills.io/fastidious/twtxter/twtxt"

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

// verifiedDomain adds a domain for b and verifies it.
func (p *testPod) verifiedDomain(b *browser, txt map[string][]string, host string) {
	p.t.Helper()
	var d api.Domain
	if code, prob := b.do("POST", "/api/me/domains", api.DomainRequest{Host: host}, &d); code != 201 {
		p.t.Fatalf("add %s: %d %v", host, code, prob)
	}
	txt[d.RecordName] = []string{d.RecordValue}
	if code, prob := b.do("POST", "/api/me/domains/"+host+"/verify", nil, &d); code != 200 || d.VerifiedAt == 0 {
		p.t.Fatalf("verify %s: %d %v %+v", host, code, prob, d)
	}
}

func (b *browser) domains() []api.Domain {
	b.p.t.Helper()
	var out struct{ Items []api.Domain }
	if code, prob := b.do("GET", "/api/me/domains", nil, &out); code != 200 {
		b.p.t.Fatalf("domains: %d %v", code, prob)
	}
	return out.Items
}

func (b *browser) ownFeed() api.FeedRef {
	b.p.t.Helper()
	var s api.Session
	b.do("GET", "/api/session", nil, &s)
	if s.User == nil {
		b.p.t.Fatal("not signed in")
	}
	return s.User.Feed
}

// A verified domain can become the feed's main address while the feed is
// empty: its identity, which twts are hashed with, and how people see it.
// Once there are twts it stays, even when the domain goes.
func TestMainDomain(t *testing.T) {
	p, _, _, people := syncPod(t)
	ada, bob, carol := people["ada"], people["bob"], people["carol"]
	txt := map[string][]string{}
	p.s.lookupTXT = func(_ context.Context, name string) ([]string, error) { return txt[name], nil }
	const dom, pod = "http://feed.example.com/twtxt.txt", "http://pod.test/~ada/twtxt.txt"

	if code, _ := ada.do("POST", "/api/me/domains", api.DomainRequest{Host: "feed.example.com"}, nil); code != 201 {
		t.Fatal("add")
	}
	if code, _ := ada.do("POST", "/api/me/domains/feed.example.com/main", nil, nil); code != 409 {
		t.Errorf("made an unverified domain main: %d", code)
	}
	ada.do("DELETE", "/api/me/domains/feed.example.com", nil, nil)
	p.verifiedDomain(ada, txt, "feed.example.com")
	if ds := ada.domains(); len(ds) != 1 || ds[0].Main || !ds[0].Switchable {
		t.Fatalf("before: %+v", ds)
	}
	if code, _ := bob.do("POST", "/api/me/domains/feed.example.com/main", nil, nil); code != 404 {
		t.Errorf("bob made ada's domain main: %d", code)
	}

	var got struct{ Items []api.Domain }
	if code, prob := ada.do("POST", "/api/me/domains/feed.example.com/main", nil, &got); code != 200 || len(got.Items) != 1 || !got.Items[0].Main || !got.Items[0].Switchable {
		t.Fatalf("make main: %d %v %+v", code, prob, got)
	}
	_, body := p.served("ada")
	if !strings.Contains(body, "# url = "+dom+"\n# url = "+pod+"\n") {
		t.Errorf("feed after making the domain main:\n%s", body)
	}
	if code, _, b := p.onHost("feed.example.com", "/twtxt.txt"); code != 200 || b != body {
		t.Errorf("the domain serves something else: %d", code)
	}
	if me := ada.ownFeed(); me.URL != dom || me.Handle != "feed.example.com" {
		t.Errorf("ada's own feed: %+v", me)
	}
	// Following the pod's address follows the feed, known by the domain.
	if ref := bob.follow(pod); ref.URL != dom || ref.Handle != "feed.example.com" {
		t.Errorf("bob followed %+v", ref)
	}

	// Twts are hashed with the domain; then the main address stays.
	tw := ada.post(api.PostRequest{Text: "Hello from my own domain"})
	if want, _ := twtxt.Hash(dom, time.UnixMilli(tw.CreatedAt).UTC(), "Hello from my own domain"); tw.Hash != want {
		t.Errorf("hash %s, want %s (hashed with %s)", tw.Hash, want, dom)
	}
	if tw.Feed.Handle != "feed.example.com" {
		t.Errorf("twt's handle: %+v", tw.Feed)
	}
	if code, _ := ada.do("DELETE", "/api/me/domains/feed.example.com/main", nil, nil); code != 409 {
		t.Errorf("switched back with twts: %d", code)
	}
	if ds := ada.domains(); !ds[0].Main || ds[0].Switchable {
		t.Errorf("after posting: %+v", ds)
	}
	// Mentions of the pod's address still mention ada.
	bob.post(api.PostRequest{Text: "Hi @<ada " + pod + ">"})
	var mentions api.Page[api.Twt]
	ada.do("GET", "/api/mentions", nil, &mentions)
	if len(mentions.Items) != 1 {
		t.Errorf("ada's mentions: %+v", mentions.Items)
	}

	// Removed, the domain leaves the pod, but stays the feed's identity:
	// its twts keep their hashes.
	if code, _ := ada.do("DELETE", "/api/me/domains/feed.example.com", nil, nil); code != 204 {
		t.Fatalf("delete: %d", code)
	}
	if _, body := p.served("ada"); !strings.Contains(body, "# url = "+dom+"\n# url = "+pod+"\n") {
		t.Errorf("feed after removing the main domain:\n%s", body)
	}
	if me := ada.ownFeed(); me.URL != pod || me.Handle != "pod.test" {
		t.Errorf("ada's own feed after removing: %+v", me)
	}
	if code, _ := ada.do("GET", "/api/twts/"+tw.Hash, nil, nil); code != 200 {
		t.Errorf("ada's twt after removing the domain: %d", code)
	}
	// Back, it can be main again: it's the identity already.
	p.verifiedDomain(ada, txt, "feed.example.com")
	if ds := ada.domains(); ds[0].Main || !ds[0].Switchable {
		t.Errorf("back: %+v", ds)
	}
	if code, prob := ada.do("POST", "/api/me/domains/feed.example.com/main", nil, nil); code != 200 {
		t.Errorf("make main again: %d %v", code, prob)
	}

	// An empty feed switches back and forth freely.
	const cdom, cpod = "http://carol.example.com/twtxt.txt", "http://pod.test/~carol/twtxt.txt"
	p.verifiedDomain(carol, txt, "carol.example.com")
	if code, prob := carol.do("POST", "/api/me/domains/carol.example.com/main", nil, &got); code != 200 || !got.Items[0].Main {
		t.Fatalf("carol's main: %d %v %+v", code, prob, got)
	}
	var back struct{ Items []api.Domain }
	if code, prob := carol.do("DELETE", "/api/me/domains/carol.example.com/main", nil, &back); code != 200 || back.Items[0].Main {
		t.Errorf("switch back: %d %v %+v", code, prob, back)
	}
	if _, body := p.served("carol"); !strings.Contains(body, "# url = "+cpod+"\n# url = "+cdom+"\n") {
		t.Errorf("carol's feed after switching back:\n%s", body)
	}
	carol.do("POST", "/api/me/domains/carol.example.com/main", nil, nil)
	carol.do("DELETE", "/api/me/domains/carol.example.com", nil, nil)
	if _, body := p.served("carol"); strings.Contains(body, "carol.example.com") {
		t.Errorf("carol's removed domain stayed in her empty feed:\n%s", body)
	}
	if me := carol.ownFeed(); me.URL != cpod {
		t.Errorf("carol's own feed: %+v", me)
	}
}

// A pod domain, which an admin adds, serves the feed of each person who
// uses it at /~nick/twtxt.txt, and can be their main address.
func TestPodDomains(t *testing.T) {
	p, _, _, people := syncPod(t)
	ada, bob, carol := people["ada"], people["bob"], people["carol"]
	const host = "pods.example.com"
	bobURL, carolURL := "http://"+host+"/~bob/twtxt.txt", "http://"+host+"/~carol/twtxt.txt"

	var d api.AdminDomain
	if code, prob := ada.do("POST", "/api/admin/domains", api.DomainRequest{Host: "Pods.Example.com"}, &d); code != 201 || !d.Pod || d.Host != host {
		t.Fatalf("add pod domain: %d %v %+v", code, prob, d)
	}
	if code, _ := bob.do("POST", "/api/admin/domains", api.DomainRequest{Host: "other.example.com"}, nil); code != 403 {
		t.Errorf("bob added a pod domain: %d", code)
	}
	for _, bad := range []string{"localhost", "pod.test", host} {
		if code, _ := ada.do("POST", "/api/admin/domains", api.DomainRequest{Host: bad}, nil); code != 422 && code != 409 {
			t.Errorf("added pod domain %q: %d", bad, code)
		}
	}
	// A host is someone's own domain or the pod's, never both.
	if code, _ := bob.do("POST", "/api/me/domains", api.DomainRequest{Host: "mine.example.com"}, nil); code != 201 {
		t.Fatal("bob's own domain")
	}
	if code, prob := ada.do("POST", "/api/admin/domains", api.DomainRequest{Host: "mine.example.com"}, nil); code != 409 || !strings.Contains(prob.Fields["host"], "bob's own domain") {
		t.Errorf("made bob's domain the pod's: %d %+v", code, prob)
	}
	if code, prob := bob.do("POST", "/api/me/domains", api.DomainRequest{Host: host}, nil); code != 409 || !strings.Contains(prob.Fields["host"], "pod's domains") {
		t.Errorf("bob took the pod's domain: %d %+v", code, prob)
	}
	if code := p.ask(host); code != 200 {
		t.Errorf("ask for the pod domain: %d", code)
	}

	// Offered to everyone; used by nobody yet.
	var mine api.Domain
	for _, x := range bob.domains() {
		if x.Host == host {
			mine = x
		}
	}
	if !mine.Pod || mine.InUse || mine.FeedURL != bobURL || mine.Switchable {
		t.Fatalf("bob's view of the pod domain: %+v", mine)
	}
	if code, _, _ := p.onHost(host, "/~bob/twtxt.txt"); code != 404 {
		t.Errorf("feed of someone who doesn't use it: %d", code)
	}
	for path, want := range map[string]string{"/": "http://pod.test/", "/~bob": "http://pod.test/~bob", "/login": "http://pod.test/login"} {
		if code, hdr, _ := p.onHost(host, path); code != 301 || hdr.Get("Location") != want {
			t.Errorf("%s on the pod domain: %d %s", path, code, hdr.Get("Location"))
		}
	}
	if code, _ := bob.do("POST", "/api/me/domains/"+host+"/main", nil, nil); code != 409 {
		t.Errorf("made a pod domain main before using it: %d", code)
	}

	var got struct{ Items []api.Domain }
	if code, prob := bob.do("POST", "/api/me/domains/"+host+"/use", nil, &got); code != 200 {
		t.Fatalf("use: %d %v", code, prob)
	}
	if x := got.Items[len(got.Items)-1]; !x.InUse || x.Main || !x.Switchable {
		t.Errorf("after using: %+v", x)
	}
	code, _, body := p.onHost(host, "/~bob/twtxt.txt")
	if code != 200 || !strings.Contains(body, "# url = http://pod.test/~bob/twtxt.txt\n# url = "+bobURL+"\n") {
		t.Errorf("bob's feed on the pod domain: %d\n%s", code, body)
	}
	if code, _, _ := p.onHost(host, "/~ada/twtxt.txt"); code != 404 {
		t.Errorf("ada's feed, who doesn't use it: %d", code)
	}

	// carol makes it her main address and posts as carol@pods.example.com.
	carol.do("POST", "/api/me/domains/"+host+"/use", nil, nil)
	var main struct{ Items []api.Domain }
	if code, prob := carol.do("POST", "/api/me/domains/"+host+"/main", nil, &main); code != 200 || !main.Items[0].Main {
		t.Fatalf("carol's main: %d %v %+v", code, prob, main)
	}
	if me := carol.ownFeed(); me.URL != carolURL || me.Handle != host {
		t.Errorf("carol's own feed: %+v", me)
	}
	tw := carol.post(api.PostRequest{Text: "Hello from the pod's domain"})
	if want, _ := twtxt.Hash(carolURL, time.UnixMilli(tw.CreatedAt).UTC(), "Hello from the pod's domain"); tw.Hash != want {
		t.Errorf("hash %s, want %s", tw.Hash, want)
	}
	if ref := bob.follow(carolURL); ref.URL != carolURL || ref.Handle != host {
		t.Errorf("bob followed %+v", ref)
	}

	// bob stops: his feed drops the address, and the domain his feed.
	if code, _ := bob.do("DELETE", "/api/me/domains/"+host, nil, nil); code != 204 {
		t.Errorf("stop using: %d", code)
	}
	if _, body := p.served("bob"); strings.Contains(body, bobURL) {
		t.Errorf("bob's feed after he stopped:\n%s", body)
	}
	if code, _, _ := p.onHost(host, "/~bob/twtxt.txt"); code != 404 {
		t.Errorf("bob's feed after he stopped: %d", code)
	}

	// Removed by the admin, the domain goes; carol's feed keeps it as its
	// identity, her twts their hashes, and the pod's address is main again.
	if code, _ := ada.do("DELETE", "/api/admin/domains/"+host, nil, nil); code != 204 {
		t.Fatalf("remove pod domain: %d", code)
	}
	if code := p.ask(host); code != 404 {
		t.Errorf("ask after removing: %d", code)
	}
	if _, body := p.served("carol"); !strings.Contains(body, "# url = "+carolURL+"\n# url = http://pod.test/~carol/twtxt.txt\n") {
		t.Errorf("carol's feed after the domain went:\n%s", body)
	}
	if me := carol.ownFeed(); me.URL != "http://pod.test/~carol/twtxt.txt" {
		t.Errorf("carol's own feed after the domain went: %+v", me)
	}
	if code, _ := carol.do("GET", "/api/twts/"+tw.Hash, nil, nil); code != 200 {
		t.Errorf("carol's twt after the domain went: %d", code)
	}
	var all []api.AdminDomain
	ada.do("GET", "/api/admin/domains", nil, &all)
	for _, x := range all {
		if x.Pod {
			t.Errorf("pod domain left: %+v", x)
		}
	}
}
