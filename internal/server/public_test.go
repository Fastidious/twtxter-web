package server

import (
	"context"
	"encoding/binary"
	"html"
	"image/png"
	"regexp"
	"strings"
	"testing"

	"git.mills.io/fastidious/twtxter-web/internal/api"
	"git.mills.io/fastidious/twtxter-web/internal/media/mediatest"
)

// meta reads a page's <meta property|name=... content=...> tags.
func meta(page string) map[string]string {
	out := map[string]string{}
	for _, m := range regexp.MustCompile(`<meta (?:property|name)="([^"]+)" content="([^"]*)">`).FindAllStringSubmatch(page, -1) {
		if _, ok := out[m[1]]; !ok {
			out[m[1]] = html.UnescapeString(m[2])
		}
	}
	return out
}

// The profile and twts of the people here, for anyone, with the tags a
// chat app reads to unfurl a link.
func TestPublicPages(t *testing.T) {
	p, fx, _, people := syncPod(t)
	ada, bob := people["ada"], people["bob"]
	var up api.Upload
	ada.send("POST", "/api/uploads", "lake.jpg", mediatest.WithExif(mediatest.Photo(400, 300), binary.BigEndian, 6), &up)
	tw := ada.post(api.PostRequest{Text: `Dawn at the "lake" <3 & more`, Images: []api.PostImage{{UploadID: up.ID, Alt: "Mist on water"}}})
	plain := ada.post(api.PostRequest{Text: "Just words today"})
	anon := p.browser()

	// The API, signed out.
	var f api.Feed
	if code, prob := anon.do("GET", "/api/public/users/ada", nil, &f); code != 200 || f.Nick != "ada" || f.Twts != 2 {
		t.Fatalf("public user: %d %v %+v", code, prob, f)
	}
	var page api.Page[api.Twt]
	if code, _ := anon.do("GET", "/api/public/users/ada/twts", nil, &page); code != 200 || len(page.Items) != 2 || page.Items[0].Hash != plain.Hash {
		t.Fatalf("public twts: %d %d", code, len(page.Items))
	}
	if page.Items[0].State.Own || page.Items[0].State.Bookmarked {
		t.Errorf("a signed-out reader's state: %+v", page.Items[0].State)
	}
	var got api.Twt
	if code, _ := anon.do("GET", "/api/public/twts/"+tw.Hash, nil, &got); code != 200 || got.Hash != tw.Hash {
		t.Fatalf("public twt: %d", code)
	}
	for _, path := range []string{"/api/public/users/nobody", "/api/public/twts/" + strings.Repeat("a", 12)} {
		if code, _ := anon.do("GET", path, nil, nil); code != 404 {
			t.Errorf("%s: %d", path, code)
		}
	}
	// A twt from a feed the pod fetched isn't the pod's to show.
	bob.follow(fx.feed("lyse"))
	p.sync()
	var remote api.Page[api.Twt]
	bob.do("GET", "/api/timeline", nil, &remote)
	for _, r := range remote.Items {
		if !r.Feed.Local {
			if code, _ := anon.do("GET", "/api/public/twts/"+r.Hash, nil, nil); code != 404 {
				t.Errorf("a fetched twt, signed out: %d", code)
			}
			break
		}
	}

	// A twt's page: escaped, its image large, its size known.
	code, _, body := p.get("/~ada/" + tw.Hash)
	m := meta(body)
	// Messages shows the title alone: it carries the words.
	if code != 200 || m["og:type"] != "article" || m["og:title"] != `ada: “Dawn at the “lake” <3 & more”` {
		t.Fatalf("twt page: %d %v\n%s", code, m, body)
	}
	if want := `Dawn at the “lake” <3 & more`; m["og:description"] != want {
		t.Errorf("og:description %q", m["og:description"])
	}
	if strings.Contains(body, `<3 & more`) {
		t.Error("the twt's text is in the page unescaped")
	}
	name := strings.TrimPrefix(up.URL, "http://pod.test/media/")
	if m["og:image"] != "http://pod.test/media/"+name || m["og:image:width"] != "300" || m["og:image:height"] != "400" ||
		m["twitter:card"] != "summary_large_image" || m["og:image:alt"] != "Mist on water" {
		t.Errorf("twt image tags: %v", m)
	}
	if m["og:url"] != "http://pod.test/~ada/"+tw.Hash || m["article:published_time"] == "" {
		t.Errorf("og:url %q, published %q", m["og:url"], m["article:published_time"])
	}
	if !strings.Contains(body, `<link rel="alternate" type="text/plain" href="http://pod.test/~ada/twtxt.txt">`) {
		t.Error("no link to the feed for twtxt clients")
	}
	if !strings.HasPrefix(body, "<!doctype html><head><title>ada: “Dawn at the") {
		t.Errorf("title: %.120s", body)
	}

	// Without an image, the avatar, under the size Messages spreads
	// across the card.
	if m := meta(func() string { _, _, b := p.get("/~ada/" + plain.Hash); return b }()); m["og:image"] != "http://pod.test/~ada/avatar?s=128" ||
		m["og:image:width"] != "128" || m["twitter:card"] != "summary" || m["og:title"] != "ada: “Just words today”" {
		t.Errorf("plain twt: %v", m)
	}

	// A reply's words are its own, not the lines it quotes; a twt with no
	// words is named by its author.
	quoting := ada.post(api.PostRequest{Text: "> Just words today\nAnd mine too", ReplyTo: plain.Hash})
	if m := meta(func() string { _, _, b := p.get("/~ada/" + quoting.Hash); return b }()); m["og:description"] != "And mine too" {
		t.Errorf("a quoting reply: %v", m)
	}
	var up2 api.Upload
	ada.send("POST", "/api/uploads", "only.jpg", mediatest.Photo(200, 200), &up2)
	pic := ada.post(api.PostRequest{Images: []api.PostImage{{UploadID: up2.ID}}})
	if m := meta(func() string { _, _, b := p.get("/~ada/" + pic.Hash); return b }()); m["og:title"] != "ada (@ada@pod.test)" || m["og:description"] != "" || m["twitter:card"] != "summary_large_image" {
		t.Errorf("a picture alone: %v", m)
	}

	// Its conversation's page: the same twt, at its own address.
	code, _, body = p.get("/t/" + plain.Hash)
	if m := meta(body); code != 200 || m["og:title"] != "ada: “Just words today”" || m["og:url"] != "http://pod.test/t/"+plain.Hash {
		t.Errorf("conversation page: %d %v", code, m)
	}

	// The app's other pages unfurl as the pod, with its icon, keeping
	// the app's title; with no description, none.
	code, _, body = p.get("/")
	if m := meta(body); code != 200 || m["og:title"] != "twtxter" || m["og:url"] != "http://pod.test/" ||
		m["og:image"] != "http://pod.test/icons/maskable-512.png" || m["og:image:width"] != "512" || m["og:description"] != "" || m["og:site_name"] != "" ||
		strings.Contains(body, "<title>") {
		t.Errorf("home page: %d %v", code, m)
	}
	if m := meta(func() string { _, _, b := p.get("/join/abc123"); return b }()); m["og:title"] != "Join twtxter" {
		t.Errorf("invitation: %v", m)
	}

	// The profile.
	code, _, body = p.get("/~ada")
	if m := meta(body); code != 200 || m["og:type"] != "profile" || m["og:url"] != "http://pod.test/~ada" || m["og:description"] != "ada's twtxt feed on twtxter" {
		t.Errorf("profile page: %d %v", code, m)
	}

	// Nobody, no twt, a twt by someone else: not found, the page still the client's.
	for _, path := range []string{"/~nobody", "/~ada/" + strings.Repeat("b", 12), "/~bob/" + tw.Hash} {
		if code, _, body := p.get(path); code != 404 || !strings.Contains(body, "Not found") {
			t.Errorf("%s: %d", path, code)
		}
	}

	// A held twt isn't public until it goes out.
	set := *ada.session().Settings
	set.HoldSeconds = 600
	if code, prob := ada.do("PUT", "/api/me/settings", set, nil); code != 200 {
		t.Fatalf("settings: %d %v", code, prob)
	}
	held := ada.post(api.PostRequest{Text: "Not yet"})
	if code, _, _ := p.get("/~ada/" + held.Hash); code != 404 {
		t.Errorf("held twt page: %d", code)
	}
	if code, _ := anon.do("GET", "/api/public/twts/"+held.Hash, nil, nil); code != 404 {
		t.Errorf("held twt API: %d", code)
	}

	// The avatar, for anyone: drawn without an upload.
	code, hdr, body := p.get("/~bob/avatar")
	if code != 200 || hdr.Get("Content-Type") != "image/png" {
		t.Fatalf("drawn avatar: %d %v", code, hdr)
	}
	if img, err := png.Decode(strings.NewReader(body)); err != nil || img.Bounds().Dx() != 256 {
		t.Errorf("drawn avatar: %v", err)
	}
	for q, want := range map[string]int{"?s=128": 128, "?s=4": 256, "?s=9999": 256, "?s=x": 256} {
		_, _, body := p.get("/~bob/avatar" + q)
		if img, err := png.Decode(strings.NewReader(body)); err != nil || img.Bounds().Dx() != want {
			t.Errorf("drawn avatar%s: %v, want %d", q, err, want)
		}
	}
	// Images and avatars in public pages load signed out.
	if res, err := anon.c.Get(p.srv.URL + "/av/" + itoa(f.ID)); err != nil || res.StatusCode == 401 {
		t.Errorf("/av signed out: %v %v", res.StatusCode, err)
	}
}

func TestCut(t *testing.T) {
	for _, c := range []struct {
		in   string
		n    int
		want string
	}{
		{"short", 10, "short"},
		{"  spaced   out  ", 10, "spaced out"},
		{"the whole valley turned gold", 26, "the whole valley turned…"},
		{"the whole valley turned gold", 24, "the whole valley turned…"},
		{"supercalifragilisticexpialidocious", 10, "supercali…"},
		{"a supercalifragilisticexpialidocious", 30, "a supercalifragilisticexpiali…"},
	} {
		if got := cut(c.in, c.n); got != c.want {
			t.Errorf("cut(%q, %d) = %q, want %q", c.in, c.n, got, c.want)
		}
	}
}

// A twt's words join as written: no space before the punctuation after a
// link, a mention or a tag.
func TestPlainText(t *testing.T) {
	body := []api.Block{
		{T: "p", C: []api.Inline{
			{T: "text", V: "See "}, {T: "link", Text: "https://twtxter.com/"}, {T: "text", V: ". Hi "},
			{T: "mention", Nick: "lyse"}, {T: "text", V: ", about "}, {T: "tag", V: "vim"}, {T: "text", V: "!"},
			{T: "br"}, {T: "text", V: "Next line"},
		}},
		{T: "ul", Items: [][]api.Inline{{{T: "text", V: "one"}}, {{T: "text", V: "two"}}}},
		{T: "code", Text: "go run ."},
	}
	if got, want := plainText(body), "See https://twtxter.com/. Hi @lyse, about #vim! Next line one two go run ."; got != want {
		t.Errorf("plainText = %q, want %q", got, want)
	}
}

// The pod's description: an admin writes it, everyone's session carries
// it, and the pod's own pages unfurl with it.
func TestPodDescription(t *testing.T) {
	p, _, _, people := syncPod(t)
	ada, bob := people["ada"], people["bob"]
	anon := p.browser()

	code, prob := bob.do("PUT", "/api/admin/description", api.PodDescriptionRequest{Description: "Mine"}, nil)
	expect(t, "bob setting it", code, prob, 403, "not_admin")
	code, prob = ada.do("PUT", "/api/admin/description", api.PodDescriptionRequest{Description: strings.Repeat("a", 301)}, nil)
	expect(t, "too long", code, prob, 422, "too_long")

	var pod api.Pod
	code, prob = ada.do("PUT", "/api/admin/description", api.PodDescriptionRequest{Description: "  Short notes,\n in plain   text. "}, &pod)
	expect(t, "ada setting it", code, prob, 200, "")
	if pod.Description != "Short notes, in plain text." || anon.session().Pod.Description != pod.Description {
		t.Errorf("description: %q, signed out %q", pod.Description, anon.session().Pod.Description)
	}
	if m := meta(func() string { _, _, b := p.get("/"); return b }()); m["og:description"] != "Short notes, in plain text." || m["description"] != m["og:description"] {
		t.Errorf("home page: %v", m)
	}
	// An invitation keeps its own words.
	if m := meta(func() string { _, _, b := p.get("/join/abc123"); return b }()); m["og:description"] != "An invitation to twtxter, a twtxt pod." {
		t.Errorf("invitation: %v", m)
	}
	// It's kept: a restarted pod loads it.
	p.s.description.Store(nil)
	if err := p.s.loadPodDescription(context.Background()); err != nil || p.s.podDescription() != "Short notes, in plain text." {
		t.Errorf("reloaded: %q %v", p.s.podDescription(), err)
	}
	// Empty removes it.
	ada.do("PUT", "/api/admin/description", api.PodDescriptionRequest{Description: " "}, &pod)
	if pod.Description != "" || meta(func() string { _, _, b := p.get("/"); return b }())["og:description"] != "" {
		t.Errorf("removed: %q", pod.Description)
	}
}

// A profile's description shows in typographic punctuation, its link as
// typed: on the feed's page, its card, the public page and the unfurl. The
// feed and the Settings form keep what was typed.
func TestSmartDescription(t *testing.T) {
	p, _, _, people := syncPod(t)
	ada, bob := people["ada"], people["bob"]
	raw := `Ada's "notes" -- more at https://ada.example/a--b...`
	shown := `Ada’s “notes” – more at https://ada.example/a--b…`
	if code, prob := ada.do("PUT", "/api/me/profile", api.Profile{Description: raw, Links: []api.Link{}}, nil); code != 200 {
		t.Fatalf("profile: %d %v", code, prob)
	}
	if _, body := p.served("ada"); !strings.Contains(body, "# description = "+raw+"\n") {
		t.Errorf("ada's feed lacks her description as typed:\n%s", body)
	}
	var prof api.Profile
	if ada.do("GET", "/api/me/profile", nil, &prof); prof.Description != raw {
		t.Errorf("Settings: %q", prof.Description)
	}
	var pub api.Feed
	if p.browser().do("GET", "/api/public/users/ada", nil, &pub); pub.Description != shown {
		t.Errorf("public page: %q", pub.Description)
	}
	var f api.Feed
	if bob.do("GET", "/api/feeds/"+itoa(pub.ID), nil, &f); f.Description != shown {
		t.Errorf("feed page: %q", f.Description)
	}
	var card api.Card
	if bob.do("GET", "/api/feeds/"+itoa(pub.ID)+"/card", nil, &card); card.Feed.Description != shown {
		t.Errorf("card: %q", card.Feed.Description)
	}
	if m := meta(func() string { _, _, b := p.get("/~ada"); return b }()); m["og:description"] != shown || m["description"] != shown {
		t.Errorf("unfurl: %q, %q", m["og:description"], m["description"])
	}
}

// A profile's page names its links as its owner's own (rel="me") in the
// HTML itself, which is all Mastodon reads to verify a link to it. Twts'
// pages don't, whatever they link.
func TestProfileLinksVerify(t *testing.T) {
	p, _, _, people := syncPod(t)
	ada := people["ada"]
	if _, _, body := p.get("/~ada"); strings.Contains(body, `rel="me"`) {
		t.Errorf("no links yet, but:\n%s", body)
	}
	links := []api.Link{
		{Title: "Mastodon", URL: "https://social.example/@ada"},
		{Title: "Odd", URL: `http://ada.example/?a="><script>&b=1`},
		{Title: "Capsule", URL: "gemini://ada.example/"},
	}
	if code, prob := ada.do("PUT", "/api/me/profile", api.Profile{Links: links}, nil); code != 200 {
		t.Fatalf("profile: %d %v", code, prob)
	}
	tw := ada.post(api.PostRequest{Text: "See https://social.example/@bob"})

	_, _, body := p.get("/~ada")
	if want := `<link rel="me" href="https://social.example/@ada">`; !strings.Contains(body, want) {
		t.Errorf("the profile lacks %s:\n%s", want, body)
	}
	if strings.Contains(body, "<script>&b") || !strings.Contains(body, "&lt;script&gt;&amp;b=1") {
		t.Errorf("a link's address isn't escaped:\n%s", body)
	}
	if n := strings.Count(body, `rel="me"`); n != 2 {
		t.Errorf("%d rel=me links, want the two on the web:\n%s", n, body)
	}
	if _, _, body := p.get("/~ada/" + tw.Hash); strings.Contains(body, `rel="me"`) {
		t.Errorf("a twt's page has rel=me:\n%s", body)
	}
}
