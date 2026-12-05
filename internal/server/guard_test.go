package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"git.mills.io/fastidious/twtxter-web/internal/api"
	"git.mills.io/fastidious/twtxter-web/internal/config"
)

// A pod that allows no private addresses reaches nothing on its own
// machine: not for a feed, a peek, an image or a link's card.
func TestSSRF(t *testing.T) {
	p, _, _, people := syncPod(t, func(c *config.Config) { c.Fetch.AllowPrivate = nil })
	ada := people["ada"]
	var hits atomic.Int32
	secret := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		switch {
		case strings.HasSuffix(r.URL.Path, ".txt"):
			_, _ = w.Write([]byte("2026-12-01T10:00:00Z\tinternal secrets\n"))
		case strings.HasSuffix(r.URL.Path, ".png"):
			w.Header().Set("Content-Type", "image/png")
		default:
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(`<head><title>Router admin</title></head>`))
		}
	}))
	defer secret.Close()
	local := strings.Replace(secret.URL, "127.0.0.1", "localhost", 1)

	// A followed feed is fetched by the pod's sync, and refused.
	f := ada.follow(secret.URL + "/twtxt.txt")
	p.sync()
	var feed api.Feed
	ada.do("GET", "/api/feeds/"+itoa(f.ID), nil, &feed)
	if feed.Status == "ok" || feed.Twts != 0 {
		t.Errorf("followed feed on 127.0.0.1: status %s, %d twts", feed.Status, feed.Twts)
	}

	// Opening one by its address peeks at it, and is refused.
	for _, u := range []string{local + "/twtxt.txt", "http://169.254.169.254/latest/meta-data/", "http://[::1]:9/twtxt.txt"} {
		var got api.Feed
		ada.do("POST", "/api/feeds/lookup", api.LookupRequest{URL: u}, &got)
		if got.Twts != 0 {
			t.Errorf("peek at %s: %+v", u, got)
		}
	}

	// Images come through the proxy, which won't fetch them.
	for _, src := range []string{secret.URL + "/a.png", local + "/a.png"} {
		res, err := ada.c.Get(p.srv.URL + "/img?u=" + url.QueryEscape(src) + "&s=" + p.s.sign(src))
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode == http.StatusOK {
			t.Errorf("image proxy served %s", src)
		}
	}

	// Link cards are fetched in the background, and get nothing.
	p.s.fetchPreview(context.Background(), secret.URL+"/admin")
	pv, err := p.st.Previews(context.Background(), []string{secret.URL + "/admin"})
	if err != nil || len(pv) != 1 || pv[secret.URL+"/admin"].Status != "none" {
		t.Errorf("preview of a loopback page: %+v %v", pv, err)
	}

	if n := hits.Load(); n != 0 {
		t.Errorf("the server on 127.0.0.1 was reached %d times", n)
	}
}
