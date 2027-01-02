package relme

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	base, _ := url.Parse("https://ada.example/about")
	got, err := Parse(base, strings.NewReader(`<!doctype html><head>
		<link rel="me" href="https://pod.example/~ada">
		<link rel="stylesheet" href="/me.css">
		<!-- <link rel="me" href="https://comment.example/"> --></head>
		<body><a rel="nofollow ME noopener" href=" https://b.example/?a=1&amp;b=2 ">b</a>
		<a rel="meh" href="https://meh.example/">no</a><a href="https://plain.example/">no</a>
		<a rel="me">no</a><a rel="me" href="mailto:ada@ada.example">no</a>
		<a rel="me" href="/~ada/twtxt.txt">own</a><a rel="me" href="https://pod.example/~ada">again</a>`))
	want := []string{"https://pod.example/~ada", "https://b.example/?a=1&b=2", "https://ada.example/~ada/twtxt.txt"}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("got %q, %v; want %q", got, err, want)
	}
}

func TestNames(t *testing.T) {
	addrs := []string{"https://pod.example/~ada/twtxt.txt", "https://ada.example/twtxt.txt", "https://shared.example/feeds/ada.txt"}
	for me, want := range map[string]bool{
		"https://pod.example/~ada":             true,
		"https://POD.example/~ada/":            true,
		"https://pod.example/~ada/twtxt.txt":   true,
		"https://ada.example":                  true,
		"https://ada.example/":                 true,
		"https://shared.example/feeds/ada.txt": true,
		"https://shared.example/feeds/":        false, // others' feeds are there too
		"https://pod.example/":                 false,
		"https://pod.example/~Ada":             false,
		"https://pod.example/~adam":            false,
		"https://pod.example/~bob":             false,
		"https://pod.example/~ada/abcdefg":     false,
	} {
		if got := Names([]string{"https://other.example/", me}, addrs); got != want {
			t.Errorf("%s: %v, want %v", me, got, want)
		}
	}
	if Names(nil, addrs) {
		t.Error("a page that names nobody")
	}
}

func TestFetch(t *testing.T) {
	const tag = `<link rel="me" href="https://pod.example/~ada">`
	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		switch r.URL.Path {
		case "/ok":
			_, _ = fmt.Fprint(w, tag)
		case "/moved":
			http.Redirect(w, r, "/ok", http.StatusMovedPermanently)
		case "/www":
			http.Redirect(w, r, "https://www.ada.example/ok", http.StatusFound)
		case "/away":
			http.Redirect(w, r, "https://evil.example/ok", http.StatusFound)
		case "/text":
			w.Header().Set("Content-Type", "text/plain")
			_, _ = fmt.Fprint(w, tag)
		case "/empty":
		case "/busy":
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = fmt.Fprint(w, tag)
		case "/cut":
			w.Header().Set("Content-Length", "90000")
			_, _ = fmt.Fprint(w, tag+strings.Repeat(" ", 5000))
		case "/long":
			_, _ = fmt.Fprint(w, strings.Repeat(" ", maxBytes)+tag)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = fmt.Fprint(w, tag)
		}
	}))
	t.Cleanup(ts.Close)
	f := &Fetcher{Client: &http.Client{Transport: &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, // every name is the test's server
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "tcp", ts.Listener.Addr().String())
		},
	}}}
	for link, want := range map[string]struct {
		n    int
		down bool
	}{
		"https://ada.example/ok":    {n: 1},
		"https://ada.example/moved": {n: 1},
		"https://ada.example/www":   {n: 1},
		"https://ada.example/away":  {},
		"https://ada.example/text":  {},
		"https://ada.example/empty": {},
		"https://ada.example/long":  {},
		"https://ada.example/gone":  {},
		"https://ada.example/busy":  {down: true},
		"https://ada.example/cut":   {down: true},
		"http://ada.example/ok":     {},
		"gemini://ada.example/ok":   {},
	} {
		got, err := f.Fetch(context.Background(), link)
		if len(got) != want.n || errors.Is(err, ErrDown) != want.down || (err != nil) != want.down {
			t.Errorf("%s: %q, %v", link, got, err)
		}
	}
}
