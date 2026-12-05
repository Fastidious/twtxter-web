// Package webui serves the web client that `make web` builds into dist.
package webui

import (
	"bytes"
	"crypto/rand"
	"embed"
	"encoding/base64"
	"io/fs"
	"net/http"
	"path"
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
// is for previews of images being attached. A <style> element needs the
// page's nonce (Radix's scroll lock adds one while a dialog is open); an
// empty nonce admits none.
func CSP(nonce string) string {
	style := "style-src 'self'"
	if nonce != "" {
		style += " 'nonce-" + nonce + "'"
	}
	return "default-src 'self'; script-src 'self'; " + style + "; img-src 'self' blob: data:; font-src 'self'; " +
		"connect-src 'self'; media-src 'self' blob:; worker-src 'self'; manifest-src 'self'; object-src 'none'; " +
		"base-uri 'none'; form-action 'self'; frame-ancestors 'none'"
}

// headMark is where index.html takes what the pod adds to each page.
const headMark = "<!--app-head-->"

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
				files.ServeHTTP(w, r)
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
	head := `<meta name="csp-nonce" content="` + nonce + `">`
	out := bytes.Replace(index, []byte(headMark), []byte(head), 1)

	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store") // the nonce is this response's only
	h.Set("Content-Security-Policy", CSP(nonce))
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
