package server

import (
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
	if code != 200 || m["og:type"] != "article" || m["og:title"] != "ada (@ada@pod.test)" {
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

	// Without an image, the avatar, small.
	if m := meta(func() string { _, _, b := p.get("/~ada/" + plain.Hash); return b }()); m["og:image"] != "http://pod.test/~ada/avatar" || m["twitter:card"] != "summary" {
		t.Errorf("plain twt image: %v", m)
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
	// Images and avatars in public pages load signed out.
	if res, err := anon.c.Get(p.srv.URL + "/av/" + itoa(f.ID)); err != nil || res.StatusCode == 401 {
		t.Errorf("/av signed out: %v %v", res.StatusCode, err)
	}
}
