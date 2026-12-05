package webui

import (
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
)

// A file of an older build is a 404, not the app: a tab still running that
// build asked for it, and HTML in a script's place fails in a way that its
// chunk-failure reload doesn't recognize. Any other path is the app.
func TestHandlerMissingAsset(t *testing.T) {
	h := handler(fstest.MapFS{
		"index.html":           {Data: []byte(`<head><!--app-head--></head>`)},
		"assets/t-new.js":      {Data: []byte(`export {}`)},
		"manifest.webmanifest": {Data: []byte(`{}`)},
	})
	for _, c := range []struct {
		path   string
		status int
		ctype  string
	}{
		{"/assets/t-new.js", 200, "text/javascript"},
		{"/assets/t-old.js", 404, "text/plain"},
		{"/t/abc", 200, "text/html"},
		{"/assetsfoo", 200, "text/html"},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", c.path, nil))
		if w.Code != c.status || !strings.HasPrefix(w.Header().Get("Content-Type"), c.ctype) {
			t.Errorf("%s: %d %s, want %d %s", c.path, w.Code, w.Header().Get("Content-Type"), c.status, c.ctype)
		}
		if c.status == 404 && w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s: Cache-Control %q", c.path, w.Header().Get("Cache-Control"))
		}
	}
}

func TestPageNonce(t *testing.T) {
	index := []byte(`<head><!--app-head--></head>`)
	seen := map[string]bool{}
	for range 2 {
		w := httptest.NewRecorder()
		page(w, httptest.NewRequest("GET", "/t/abc", nil), index)
		m := regexp.MustCompile(`content="([^"]+)"`).FindStringSubmatch(w.Body.String())
		if m == nil {
			t.Fatalf("no nonce in %q", w.Body.String())
		}
		if !strings.Contains(w.Header().Get("Content-Security-Policy"), "'nonce-"+m[1]+"'") {
			t.Errorf("CSP %q lacks the page's nonce %s", w.Header().Get("Content-Security-Policy"), m[1])
		}
		if seen[m[1]] {
			t.Error("the same nonce twice")
		}
		seen[m[1]] = true
	}
	if strings.Contains(CSP(""), "nonce") {
		t.Error("an empty nonce is in the policy")
	}
}

// A public page's head goes before the page's own title, with its status.
func TestPageHead(t *testing.T) {
	index := []byte(`<head><!--app-head--><title>twtxter</title></head>`)
	w := httptest.NewRecorder()
	r := WithHead(httptest.NewRequest("GET", "/~ada", nil), `<title>ada</title><meta property="og:type" content="profile">`, 404)
	page(w, r, index)
	body := w.Body.String()
	if w.Code != 404 || !strings.HasPrefix(body, `<head><title>ada</title><meta property="og:type" content="profile"><meta name="csp-nonce"`) {
		t.Errorf("%d %s", w.Code, body)
	}
	if strings.Count(body, "<title>") != 1 {
		t.Errorf("two titles: %s", body)
	}
	w = httptest.NewRecorder()
	page(w, httptest.NewRequest("GET", "/", nil), index)
	if w.Code != 200 || strings.Contains(w.Body.String(), "og:") || !strings.Contains(w.Body.String(), "<title>twtxter</title>") {
		t.Errorf("a plain page: %d %s", w.Code, w.Body.String())
	}
}
