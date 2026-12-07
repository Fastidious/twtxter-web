// Package webui serves the web client that `make web` builds into dist.
package webui

import (
	"bytes"
	"context"
	"crypto/rand"
	"embed"
	"encoding/base64"
	"io/fs"
	"net/http"
	"path"
	"regexp"
	"strings"
)

//go:embed all:dist
var dist embed.FS

// Built reports whether the web client was built into this binary.
func Built() bool {
	_, err := fs.Stat(dist, "dist/index.html")
	return err == nil
}

// CSP is the web client's content security policy: nothing inline, nothing
// from elsewhere. Remote images come through the pod's image proxy; blob:
// is for previews of images being attached. The one exception is YouTube's
// player, without its cookies, framed only once a reader asks a video to
// play. A <style> element needs the page's nonce (Radix's scroll lock adds
// one while a dialog is open); an empty nonce admits none.
func CSP(nonce string) string {
	style := "style-src 'self'"
	if nonce != "" {
		style += " 'nonce-" + nonce + "'"
	}
	return "default-src 'self'; script-src 'self'; " + style + "; img-src 'self' blob: data:; font-src 'self'; " +
		"connect-src 'self'; media-src 'self' blob:; frame-src https://www.youtube-nocookie.com; worker-src 'self'; " +
		"manifest-src 'self'; object-src 'none'; " +
		"base-uri 'none'; form-action 'self'; frame-ancestors 'none'"
}

// headMark is where index.html takes what the pod adds to each page.
const headMark = "<!--app-head-->"

// appTitle is index.html's own title, which a page's head replaces.
var appTitle = regexp.MustCompile(`<title>[^<]*</title>\s*`)

type headKey struct{}

type pageHead struct {
	html   string
	status int
}

// WithHead gives the page served for r more of a head (already escaped
// HTML, such as a public page's title and OpenGraph tags) and its status.
func WithHead(r *http.Request, html string, status int) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), headKey{}, pageHead{html, status}))
}

// HeadOf is what WithHead gave r: the HTML and the status, 200 if none.
func HeadOf(r *http.Request) (string, int) {
	if h, ok := r.Context().Value(headKey{}).(pageHead); ok {
		return h.html, h.status
	}
	return "", http.StatusOK
}

// Handler serves the web client's files, and index.html for any other path
// so that the client's router can handle it.
func Handler() http.Handler {
	root, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err)
	}
	if !Built() {
		return http.HandlerFunc(notBuilt)
	}
	return handler(root)
}

func handler(root fs.FS) http.Handler {
	index, err := fs.ReadFile(root, "index.html")
	if err != nil {
		panic(err)
	}
	files := http.FileServerFS(root)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if name != "" && name != "index.html" {
			if st, err := fs.Stat(root, name); err == nil && !st.IsDir() {
				if strings.HasPrefix(name, "assets/") {
					// Vite names these by content hash.
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				} else {
					w.Header().Set("Cache-Control", "no-cache")
				}
				if strings.HasSuffix(name, ".webmanifest") {
					// Not in Go's table, nor in every system's.
					w.Header().Set("Content-Type", "application/manifest+json")
				}
				files.ServeHTTP(w, r)
				return
			}
			if strings.HasPrefix(name, "assets/") {
				// A file of an older build, asked for by a tab still running
				// it. The app would come back as HTML, which the browser
				// refuses as a script without saying why; a 404 is what the
				// client's chunk-failure reload (and the router's) knows.
				w.Header().Set("Cache-Control", "no-store")
				http.NotFound(w, r)
				return
			}
		}
		page(w, r, index)
	})
}

// page writes index.html with a fresh nonce, in the policy and in a meta
// tag the client reads.
func page(w http.ResponseWriter, r *http.Request, index []byte) {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	nonce := base64.RawStdEncoding.EncodeToString(b)
	extra, status := HeadOf(r)
	head := extra + `<meta name="csp-nonce" content="` + nonce + `">`
	if strings.Contains(extra, "<title>") {
		// The page's own title, not the app's.
		index = appTitle.ReplaceAll(index, nil)
	}
	out := bytes.Replace(index, []byte(headMark), []byte(head), 1)

	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store") // the nonce is this response's only
	h.Set("Content-Security-Policy", CSP(nonce))
	w.WriteHeader(status)
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write(out)
}

func notBuilt(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusServiceUnavailable)
	_, _ = w.Write([]byte(`<!doctype html><meta charset="utf-8"><title>twtxter-web</title>
<body style="font:16px system-ui;background:#141210;color:#e8e2d9;display:grid;place-items:center;height:100vh;margin:0">
<p>This binary was built without its web client. Run <code>make web</code>, then build again.</p>`))
}
