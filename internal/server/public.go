package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html"
	"image"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/lucasb-eyer/go-colorful"
	xdraw "golang.org/x/image/draw"

	"git.mills.io/fastidious/twtxter/avatar"

	"git.mills.io/fastidious/twtxter-web/internal/api"
	"git.mills.io/fastidious/twtxter-web/internal/pod"
	"git.mills.io/fastidious/twtxter-web/internal/store"
	"git.mills.io/fastidious/twtxter-web/internal/view"
	"git.mills.io/fastidious/twtxter-web/internal/webui"
)

// Public pages: anyone may read the profile and the twts of the people on
// the pod, whose feeds are public anyway, at /~nick and /~nick/<hash>.
// The page is the web client's, with OpenGraph tags in its head so that a
// link unfurls in chat apps that never run its script.

func (s *Server) public(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/public/users/{nick}", s.publicUser)
	mux.HandleFunc("GET /api/public/users/{nick}/twts", s.publicTwts)
	mux.HandleFunc("GET /api/public/twts/{hash}", s.publicTwt)
}

// publicPath is a public page's path: a person's, or one of their twts.
var publicPath = regexp.MustCompile(`^/~([a-z0-9_]+)(?:/([a-z2-7]{7,12}))?/?$`)

// publicAvatarPath is a person's avatar for anyone: uploaded, or drawn.
var publicAvatarPath = regexp.MustCompile(`^/~([a-z0-9_]+)/avatar$`)

// localUser is the person with this nick, if they're on the pod and their
// account is open.
func (s *Server) localUser(ctx context.Context, nick string) (store.User, store.Feed, error) {
	u, err := s.st.UserByNick(ctx, nick)
	if err == nil && u.Disabled {
		err = store.ErrNotFound
	}
	if err != nil {
		return store.User{}, store.Feed{}, err
	}
	f, err := s.ownFeed(ctx, u)
	return u, f, err
}

// publicTwtOf is one of a person's twts as anyone may see it: published,
// still in their feed.
func (s *Server) publicTwtOf(ctx context.Context, f store.Feed, hash string) (store.Twt, error) {
	t, err := s.st.TwtByHash(ctx, hash)
	if err == nil && (t.FeedID != f.ID || t.Held || !t.Present) {
		err = store.ErrNotFound
	}
	return t, err
}

func (s *Server) anyone(ctx context.Context) (view.Viewer, error) {
	return s.view.Viewer(ctx, 0, false)
}

func (s *Server) publicUser(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	_, f, err := s.localUser(ctx, r.PathValue("nick"))
	if errors.Is(err, store.ErrNotFound) {
		s.problem(w, http.StatusNotFound, "not_found", "Nobody here goes by that name", "")
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	v, err := s.anyone(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out, err := s.view.Feed(ctx, v, f)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.json(w, http.StatusOK, out)
}

func (s *Server) publicTwts(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	_, f, err := s.localUser(ctx, r.PathValue("nick"))
	if errors.Is(err, store.ErrNotFound) {
		s.problem(w, http.StatusNotFound, "not_found", "Nobody here goes by that name", "")
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	v, err := s.anyone(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	c, ok := s.cursor(w, r)
	if !ok {
		return
	}
	s.page(w, r, v, store.List{View: "feed", FeedID: f.ID, Before: c})
}

func (s *Server) publicTwt(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	t, err := s.st.TwtByHash(ctx, r.PathValue("hash"))
	var f store.Feed
	if err == nil {
		var fs map[int64]store.Feed
		if fs, err = s.st.FeedsByID(ctx, []int64{t.FeedID}); err == nil {
			f = fs[t.FeedID]
		}
	}
	if err == nil && f.LocalUserID != 0 {
		var u store.User
		if u, err = s.st.UserByID(ctx, f.LocalUserID); err == nil && u.Disabled {
			err = store.ErrNotFound
		}
	}
	if err == nil && (f.LocalUserID == 0 || t.Held || !t.Present) {
		err = store.ErrNotFound
	}
	if errors.Is(err, store.ErrNotFound) {
		s.problem(w, http.StatusNotFound, "not_found", "No such twt here", "")
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	v, err := s.anyone(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out, err := s.view.Twt(ctx, v, t)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.json(w, http.StatusOK, out)
}

// publicAvatar serves a person's avatar to anyone, for their public page,
// link unfurls and notifications: the one they uploaded, else the one
// twtxter would draw for their feed.
func (s *Server) publicAvatar(w http.ResponseWriter, r *http.Request) bool {
	m := publicAvatarPath.FindStringSubmatch(r.URL.Path)
	if m == nil {
		return false
	}
	_, f, err := s.localUser(r.Context(), m[1])
	if errors.Is(err, store.ErrNotFound) {
		http.NotFound(w, r)
		return true
	}
	if err != nil {
		s.fail(w, r, err)
		return true
	}
	dir := s.sync.FeedDir(f.LocalUserID)
	for _, name := range pod.AvatarFiles {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			s.serveFile(w, r, filepath.Join(dir, name))
			return true
		}
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	_, _ = w.Write(drawnAvatar(f.URL))
	return true
}

// drawnAvatar is twtxter's avatar for a feed without one, at 256 pixels,
// in the twtxter theme's color for it.
func drawnAvatar(feedURL string) []byte {
	seed := avatar.Seed(feedURL)
	base := colorful.OkLch(0.74, 0.13, float64(seed%3600)/10).Clamped()
	small := avatar.DefaultAvatar(feedURL, base)
	big := image.NewRGBA(image.Rect(0, 0, 256, 256))
	xdraw.NearestNeighbor.Scale(big, big.Bounds(), small, small.Bounds(), xdraw.Src, nil)
	var buf bytes.Buffer
	_ = png.Encode(&buf, big)
	return buf.Bytes()
}

// publicHead is what a public page's head carries: its title, and
// OpenGraph and Twitter tags for link unfurls. It returns the page's
// status too: 404 for nobody or no twt.
func (s *Server) publicHead(r *http.Request) (string, int, bool) {
	m := publicPath.FindStringSubmatch(r.URL.Path)
	if m == nil {
		return "", 0, false
	}
	ctx := r.Context()
	_, f, err := s.localUser(ctx, m[1])
	if err != nil {
		return "<title>Not found · " + html.EscapeString(s.podName()) + "</title>", http.StatusNotFound, true
	}
	nick := m[1]
	handle := "@" + nick + "@" + view.HostOf(f.URL)
	h := head{}
	h.add("og:site_name", s.podName())
	h.link("alternate", "text/plain", f.URL) // the feed, for twtxt clients
	if m[2] == "" {
		desc := f.Description
		if desc == "" {
			desc = nick + "'s twtxt feed on " + s.podName()
		}
		h.title = nick + " (" + handle + ")"
		h.add("og:type", "profile")
		h.add("og:title", h.title)
		h.add("og:description", cut(desc, 300))
		h.add("og:url", s.cfg.PublicURL+"/~"+nick)
		h.add("profile:username", nick)
		h.image(s.cfg.PublicURL+"/~"+nick+"/avatar", 256, 256, false)
		h.name("description", cut(desc, 300))
		return h.String(), http.StatusOK, true
	}
	t, err := s.publicTwtOf(ctx, f, m[2])
	if err != nil {
		return "<title>Not found · " + html.EscapeString(s.podName()) + "</title>", http.StatusNotFound, true
	}
	v, err := s.anyone(ctx)
	if err != nil {
		return "", 0, false
	}
	tw, err := s.view.Twt(ctx, v, t)
	if err != nil {
		return "", 0, false
	}
	text := plainText(tw.Body)
	if text == "" {
		text = "A twt by " + nick
	}
	h.title = nick + ": “" + cut(text, 80) + "”"
	h.add("og:type", "article")
	h.add("og:title", nick+" ("+handle+")")
	h.add("og:description", cut(text, 300))
	h.add("og:url", s.cfg.PublicURL+"/~"+nick+"/"+t.Hash)
	h.add("article:published_time", time.UnixMilli(t.Created).UTC().Format(time.RFC3339))
	h.add("article:author", s.cfg.PublicURL+"/~"+nick)
	h.name("description", cut(text, 300))
	if img, ok := firstImage(tw.Body); ok {
		h.image(s.absolute(img.Src), img.Width, img.Height, true)
		if img.Alt != "" {
			h.add("og:image:alt", cut(img.Alt, 400))
		}
	} else {
		h.image(s.cfg.PublicURL+"/~"+nick+"/avatar", 256, 256, false)
	}
	return h.String(), http.StatusOK, true
}

func (s *Server) podName() string {
	if s.cfg.Name != "" {
		return s.cfg.Name
	}
	return s.cfg.Public.Host
}

// absolute makes a path on the pod a full URL.
func (s *Server) absolute(p string) string {
	if strings.HasPrefix(p, "/") {
		return s.cfg.PublicURL + p
	}
	return p
}

// inlines calls fn for each run of a twt's text, in order, through quotes
// and lists, until fn returns false.
func inlines(blocks []api.Block, fn func(api.Inline) bool) bool {
	for _, b := range blocks {
		for _, in := range b.C {
			if !fn(in) {
				return false
			}
		}
		for _, item := range b.Items {
			for _, in := range item {
				if !fn(in) {
					return false
				}
			}
		}
		if b.T == "code" && !fn(api.Inline{T: "code", V: b.Text}) {
			return false
		}
		if !inlines(b.B, fn) {
			return false
		}
	}
	return true
}

func firstImage(blocks []api.Block) (img api.Inline, ok bool) {
	inlines(blocks, func(in api.Inline) bool {
		if in.T == "img" {
			img, ok = in, true
		}
		return !ok
	})
	return img, ok
}

// plainText is a twt's words, for a link unfurl: its images are the
// unfurl's picture, not text.
func plainText(blocks []api.Block) string {
	var b strings.Builder
	inlines(blocks, func(in api.Inline) bool {
		switch in.T {
		case "text", "code":
			b.WriteString(in.V)
		case "tag":
			b.WriteString("#" + in.V)
		case "mention":
			b.WriteString("@" + in.Nick)
		case "link":
			b.WriteString(in.Text)
		}
		b.WriteByte(' ')
		return true
	})
	return strings.Join(strings.Fields(b.String()), " ")
}

// cut shortens text to at most n runes, with an ellipsis.
func cut(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return strings.TrimSpace(string(r[:n-1])) + "…"
}

// head collects a page's head tags, escaped.
type head struct {
	title string
	b     strings.Builder
}

func (h *head) add(property, content string) {
	fmt.Fprintf(&h.b, `<meta property="%s" content="%s">`, property, html.EscapeString(content))
}

func (h *head) name(name, content string) {
	fmt.Fprintf(&h.b, `<meta name="%s" content="%s">`, name, html.EscapeString(content))
}

func (h *head) link(rel, typ, href string) {
	fmt.Fprintf(&h.b, `<link rel="%s" type="%s" href="%s">`, rel, typ, html.EscapeString(href))
}

// image names the page's picture: large for a twt's image, else a small
// square beside the text.
func (h *head) image(src string, w, hgt int, large bool) {
	h.add("og:image", src)
	if w > 0 && hgt > 0 {
		h.add("og:image:width", strconv.Itoa(w))
		h.add("og:image:height", strconv.Itoa(hgt))
	}
	card := "summary"
	if large {
		card = "summary_large_image"
	}
	h.name("twitter:card", card)
}

func (h *head) String() string {
	return "<title>" + html.EscapeString(h.title) + "</title>" + h.b.String()
}

// withPublicHead gives the web client's page the head of a public page.
func (s *Server) withPublicHead(r *http.Request) *http.Request {
	if h, status, ok := s.publicHead(r); ok {
		return webui.WithHead(r, h, status)
	}
	return r
}
