package server

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"html"
	"image"
	"image/jpeg"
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
	"git.mills.io/fastidious/twtxter/imagecache"

	"git.mills.io/fastidious/twtxter-web/internal/api"
	"git.mills.io/fastidious/twtxter-web/internal/pod"
	"git.mills.io/fastidious/twtxter-web/internal/richtext"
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
// twtxter would draw for their feed. ?s= asks for it at most that many
// pixels a side, 16 to 256: a twt's unfurl wants it small.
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
	side, _ := strconv.Atoi(r.URL.Query().Get("s"))
	if side < 16 || side > 256 {
		side = 0
	}
	dir := s.sync.FeedDir(f.LocalUserID)
	for _, name := range pod.AvatarFiles {
		file := filepath.Join(dir, name)
		if _, err := os.Stat(file); err != nil {
			continue
		}
		if side == 0 {
			s.serveFile(w, r, file)
		} else {
			s.serveSmaller(w, r, file, side)
		}
		return true
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	_, _ = w.Write(drawnAvatar(f.URL, cmp.Or(side, 256)))
	return true
}

// serveSmaller serves an uploaded avatar at most side pixels across.
func (s *Server) serveSmaller(w http.ResponseWriter, r *http.Request, file string, side int) {
	b, err := os.ReadFile(file)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	img, err := imagecache.Decode(b, 0)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var out bytes.Buffer
	kind := "image/png"
	if filepath.Ext(file) == ".jpg" {
		kind = "image/jpeg"
		err = jpeg.Encode(&out, squareTo(img, side), &jpeg.Options{Quality: 85})
	} else {
		err = png.Encode(&out, squareTo(img, side))
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", kind)
	h.Set("Cache-Control", "public, max-age=3600")
	h.Set("Content-Security-Policy", "sandbox")
	_, _ = w.Write(out.Bytes())
}

// drawnAvatar is twtxter's avatar for a feed without one, side pixels
// across, in the twtxter theme's color for it.
func drawnAvatar(feedURL string, side int) []byte {
	seed := avatar.Seed(feedURL)
	base := colorful.OkLch(0.74, 0.13, float64(seed%3600)/10).Clamped()
	small := avatar.DefaultAvatar(feedURL, base)
	big := image.NewRGBA(image.Rect(0, 0, side, side))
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
	if m[2] == "" {
		handle := "@" + nick + "@" + view.HostOf(f.URL)
		desc := richtext.SmartPlain(f.Description)
		if desc == "" {
			desc = nick + "'s twtxt feed on " + s.podName()
		}
		h := head{}
		h.add("og:site_name", s.podName())
		h.link("alternate", "text/plain", f.URL) // the feed, for twtxt clients
		h.me(f.Links)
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
	h, ok := s.twtHead(ctx, t, f, nick, s.cfg.PublicURL+"/~"+nick+"/"+t.Hash)
	if !ok {
		return "", 0, false
	}
	return h, http.StatusOK, true
}

// convPath is a conversation's path, opened at one of its twts.
var convPath = regexp.MustCompile(`^/t/([a-z2-7]{7,12})/?$`)

// convHead is a conversation page's head: its twt's tags, if anyone
// signed out may read it. A twt by someone here always; one from
// elsewhere only while the pod is open to readers. Else, the pod's.
func (s *Server) convHead(r *http.Request) (string, bool) {
	m := convPath.FindStringSubmatch(r.URL.Path)
	if m == nil {
		return "", false
	}
	ctx := r.Context()
	t, err := s.st.TwtByHash(ctx, m[1])
	// Held isn't out yet; neither present nor archived is deleted.
	if err != nil || t.Held || !(t.Present || t.Archived) {
		return "", false
	}
	f, err := s.st.FeedByID(ctx, t.FeedID)
	if err != nil {
		return "", false
	}
	nick := ""
	if f.LocalUserID != 0 {
		u, err := s.st.UserByID(ctx, f.LocalUserID)
		if err != nil || u.Disabled {
			return "", false
		}
		nick = u.Nick
	} else if !s.openReading.Load() {
		return "", false
	}
	return s.twtHead(ctx, t, f, nick, s.cfg.PublicURL+"/t/"+t.Hash)
}

// twtHead is the head of a page that shows one twt, at pageURL. nick is
// its author's on the pod, "" for a feed from elsewhere.
//
// Messages shows a link's title alone, never its description, so the
// title carries the twt's words. It also shows any picture of 150 pixels
// or more across the whole card: a twt without one names its author's
// avatar at 128, which other apps show as a thumbnail beside the text.
func (s *Server) twtHead(ctx context.Context, t store.Twt, f store.Feed, nick, pageURL string) (string, bool) {
	v, err := s.anyone(ctx)
	if err != nil {
		return "", false
	}
	tw, err := s.view.Twt(ctx, v, t)
	if err != nil {
		return "", false
	}
	local := nick != ""
	if !local {
		nick = tw.Feed.Nick
	}
	h := head{}
	h.add("og:site_name", s.podName())
	h.link("alternate", "text/plain", f.URL) // the feed, for twtxt clients
	text := plainText(tw.Body)
	if text != "" {
		h.title = nick + ": “" + cut(text, 100) + "”"
	} else {
		h.title = nick + " (@" + nick + "@" + view.HostOf(f.URL) + ")"
	}
	h.add("og:type", "article")
	h.add("og:title", h.title)
	if text != "" {
		h.add("og:description", cut(text, 300))
		h.name("description", cut(text, 300))
	}
	h.add("og:url", pageURL)
	h.add("article:published_time", time.UnixMilli(t.Created).UTC().Format(time.RFC3339))
	if local {
		h.add("article:author", s.cfg.PublicURL+"/~"+nick)
	}
	switch img, ok := firstImage(tw.Body); {
	case ok:
		h.image(s.absolute(img.Src), img.Width, img.Height, true)
		if img.Alt != "" {
			h.add("og:image:alt", cut(img.Alt, 400))
		}
	case local:
		h.image(s.cfg.PublicURL+"/~"+nick+"/avatar?s="+strconv.Itoa(unfurlAvatar), unfurlAvatar, unfurlAvatar, false)
	default:
		h.name("twitter:card", "summary")
	}
	return h.String(), true
}

// unfurlAvatar is the side of the avatar a twt's unfurl shows: under the
// 150 pixels from which Messages spreads a picture across the card.
const unfurlAvatar = 128

// joinPath is an invitation's.
var joinPath = regexp.MustCompile(`^/join/[^/]+/?$`)

// podIcon is the app's icon, the picture of the pod's own pages: the
// maskable one, a full square, since Messages shows it across the card
// and transparent corners would show there.
const podIcon = "/icons/maskable-512.png"

// podHead is the head of the app's other pages: the pod's name and the
// description its admins wrote, so that a link to it unfurls as the pod
// (an invitation as one), with its icon. The name is the title, not the
// site's name too: a card would say it twice, where its domain does.
func (s *Server) podHead(r *http.Request) string {
	h := head{}
	h.add("og:type", "website")
	if joinPath.MatchString(r.URL.Path) {
		h.add("og:site_name", s.podName())
		h.add("og:title", "Join "+s.podName())
		h.add("og:description", "An invitation to "+s.podName()+", a twtxt pod.")
	} else {
		h.add("og:title", s.podName())
		if d := s.podDescription(); d != "" {
			h.add("og:description", d)
			h.name("description", d)
		}
	}
	h.add("og:url", s.cfg.PublicURL+r.URL.EscapedPath())
	h.image(s.cfg.PublicURL+podIcon, 512, 512, false)
	h.add("og:image:alt", s.podName())
	return h.String()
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

// own is a twt's own blocks, without the lines it quotes ("> "), unless
// it's nothing but quotes: a reply quoting its parent is about its own
// words, as its cards are (internal/view's links).
func own(blocks []api.Block) []api.Block {
	var out []api.Block
	for _, b := range blocks {
		if b.T != "quote" {
			out = append(out, b)
		}
	}
	if len(out) == 0 {
		return blocks
	}
	return out
}

func firstImage(blocks []api.Block) (img api.Inline, ok bool) {
	inlines(own(blocks), func(in api.Inline) bool {
		if in.T == "img" {
			img, ok = in, true
		}
		return !ok
	})
	return img, ok
}

// plainText is a twt's words, for a link unfurl: its images are the
// unfurl's picture, not text. Runs of a line join as written ("a link."
// stays so); lines, list items and blocks part with a space.
func plainText(blocks []api.Block) string {
	var b strings.Builder
	run := func(ins []api.Inline) {
		for _, in := range ins {
			switch in.T {
			case "text", "code":
				b.WriteString(in.V)
			case "tag":
				b.WriteString("#" + in.V)
			case "mention":
				b.WriteString("@" + in.Nick)
			case "link":
				b.WriteString(in.Text)
			default: // a line break, an image
				b.WriteByte(' ')
			}
		}
		b.WriteByte(' ')
	}
	var walk func([]api.Block)
	walk = func(bs []api.Block) {
		for _, bl := range bs {
			run(bl.C)
			for _, item := range bl.Items {
				run(item)
			}
			if bl.T == "code" {
				b.WriteString(bl.Text + " ")
			}
			walk(bl.B)
		}
	}
	walk(own(blocks))
	return strings.Join(strings.Fields(b.String()), " ")
}

// cut shortens text to at most n runes, with an ellipsis, between words
// when a space is near the end.
func cut(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)[:n]
	end := n - 1
	if i := strings.LastIndex(string(r), " "); i >= 0 {
		if at := utf8.RuneCountInString(string(r)[:i]); at >= n-20 {
			end = at
		}
	}
	return strings.TrimSpace(string(r[:end])) + "…"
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

// me says the profile's links are its owner's own pages. Mastodon verifies
// a profile that links here by finding its address among them, in the page
// as served: it runs no scripts, so the links the client draws don't count.
func (h *head) me(links []store.Link) {
	for _, l := range links {
		u := strings.TrimSpace(l.URL)
		if low := strings.ToLower(u); strings.HasPrefix(low, "https://") || strings.HasPrefix(low, "http://") {
			fmt.Fprintf(&h.b, `<link rel="me" href="%s">`, html.EscapeString(u))
		}
	}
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
	if h.title == "" {
		return h.b.String() // the app's own title stays
	}
	return "<title>" + html.EscapeString(h.title) + "</title>" + h.b.String()
}

// withPublicHead gives the web client's page its head: a public page's,
// a conversation's, else the pod's.
func (s *Server) withPublicHead(r *http.Request) *http.Request {
	if h, status, ok := s.publicHead(r); ok {
		return webui.WithHead(r, h, status)
	}
	if h, ok := s.convHead(r); ok {
		return webui.WithHead(r, h, http.StatusOK)
	}
	return webui.WithHead(r, s.podHead(r), http.StatusOK)
}
