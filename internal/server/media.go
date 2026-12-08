package server

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/image/draw"

	"git.mills.io/fastidious/twtxter/imagecache"

	"git.mills.io/fastidious/twtxter-web/internal/store"
)

// whoFollows is the multi-follower User-Agent's "Who Follows Resource": the
// nicks and feed URLs of the pod users who follow the feed the token was
// sent to, while the token lasts. A token names one feed, so swapping it
// for another feed's URL shows nothing.
func (s *Server) whoFollows(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := s.st.WhoFollowsFeed(ctx, r.URL.Query().Get("token"), s.now())
	if errors.Is(err, store.ErrNotFound) {
		http.Error(w, "This link has expired: tokens last a day.", http.StatusNotFound)
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	followers, err := s.st.PublicFollowers(ctx, id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	s.json(w, http.StatusOK, followers)
}

// imageKeyName is where the key that signs image URLs is kept.
const imageKeyName = "image_key"

func (s *Server) loadImageKey(ctx context.Context) error {
	key, err := s.st.KV(ctx, imageKeyName)
	if errors.Is(err, store.ErrNotFound) {
		key = make([]byte, 32)
		_, _ = rand.Read(key)
		err = s.st.SetKV(ctx, imageKeyName, key)
	}
	if err != nil {
		return err
	}
	s.imgKey = key
	return nil
}

func (s *Server) sign(src string) string {
	m := hmac.New(sha256.New, s.imgKey)
	m.Write([]byte(src))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil)[:16])
}

// imageURL is where a twt's image is shown from: the pod's proxy, so that
// readers' addresses never reach the image's server and the page loads
// nothing from elsewhere. The signature keeps the proxy from fetching
// whatever anyone asks.
func (s *Server) imageURL(src string) string {
	if strings.HasPrefix(src, "/") || src == "" {
		return src
	}
	if p, ok := strings.CutPrefix(src, s.cfg.PublicURL+"/media/"); ok && mediaName.MatchString(p) {
		return "/media/" + p // the pod's own upload, served as it is
	}
	return "/img?u=" + url.QueryEscape(src) + "&s=" + s.sign(src)
}

// image serves a proxied image, decoded and encoded again: what reaches
// the browser is a plain JPEG or PNG the pod drew, whatever was fetched.
func (s *Server) image(w http.ResponseWriter, r *http.Request) {
	src, sig := r.URL.Query().Get("u"), r.URL.Query().Get("s")
	if src == "" || !hmac.Equal([]byte(sig), []byte(s.sign(src))) {
		http.NotFound(w, r)
		return
	}
	s.serveImage(w, r, "img:"+src, src, func(img image.Image) image.Image { return img }, 1600)
}

// avatarSide is the most pixels an avatar keeps on a side; smaller ones,
// such as pixel art, keep their size.
const avatarSide = 192

// avatar serves a feed's avatar, cropped square.
func (s *Server) avatar(w http.ResponseWriter, r *http.Request) {
	f, ok := s.feedOr404(w, r)
	if !ok {
		return
	}
	if f.Avatar == "" {
		http.NotFound(w, r)
		return
	}
	if s.localAvatar(w, r, f) {
		return
	}
	s.serveImage(w, r, "av:"+f.Avatar, f.Avatar, square, 1024)
}

// square crops an image to its middle square, at most avatarSide wide.
func square(img image.Image) image.Image { return squareTo(img, avatarSide) }

// squareTo crops an image to its middle square, no wider than most.
func squareTo(img image.Image, most int) image.Image {
	b := img.Bounds()
	side := min(b.Dx(), b.Dy())
	crop := image.Rect(0, 0, side, side).Add(b.Min).Add(image.Pt((b.Dx()-side)/2, (b.Dy()-side)/2))
	out := min(side, most)
	dst := image.NewRGBA(image.Rect(0, 0, out, out))
	scaler := draw.Interpolator(draw.CatmullRom)
	if out == side {
		scaler = draw.NearestNeighbor // the same size: keep every pixel
	}
	scaler.Scale(dst, dst.Bounds(), img, crop, draw.Src, nil)
	return dst
}

type rendered struct {
	body []byte
	kind string
}

func (s *Server) serveImage(w http.ResponseWriter, r *http.Request, key, src string, shape func(image.Image) image.Image, maxSide int) {
	now := s.now()
	if m, ok := s.misses.get(key, now); ok {
		m.write(w, now)
		return
	}
	v, err, _ := s.flight.Do(key, func() (any, error) {
		b, err := s.images.Get(context.WithoutCancel(r.Context()), src)
		if err != nil {
			return nil, err
		}
		_, format, err := imagecache.Config(b)
		if err != nil {
			return nil, err
		}
		img, err := imagecache.Decode(b, maxSide)
		if err != nil {
			return nil, err
		}
		img = shape(img)
		var out bytes.Buffer
		if format == "jpeg" {
			err = jpeg.Encode(&out, img, &jpeg.Options{Quality: 85})
			return rendered{out.Bytes(), "image/jpeg"}, err
		}
		err = png.Encode(&out, img)
		return rendered{out.Bytes(), "image/png"}, err
	})
	if err != nil {
		s.log.Debug("image", "src", src, "err", err)
		m := missFor(err, now)
		s.misses.put(key, m, now)
		m.write(w, now)
		return
	}
	img := v.(rendered)
	h := w.Header()
	h.Set("Content-Type", img.kind)
	h.Set("Cache-Control", "private, max-age=86400")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	_, _ = w.Write(img.body)
}

// How long a failed image is remembered, so that readers scrolling past a
// dead one don't have the pod fetch it again each time. Its server saying
// it's gone, or sending what the pod can't draw, lasts; anything else,
// such as a timeout or a server error, may pass soon.
const (
	missLasting = time.Hour
	missBrief   = 5 * time.Minute
	// maxMisses bounds the list: images come from every followed feed.
	maxMisses = 4096
)

// miss is how an image failed, and until when to say so without asking
// its server again.
type miss struct {
	status int
	until  time.Time
}

// missFor names a failure: the image's server saying 404 or 410 passes on
// as 404, and anything else is the pod failing to get it, 502.
func missFor(err error, now time.Time) miss {
	msg := err.Error() // imagecache reports a status as "HTTP 404 Not Found"
	switch {
	case strings.HasPrefix(msg, "HTTP 404 ") || strings.HasPrefix(msg, "HTTP 410 "):
		return miss{http.StatusNotFound, now.Add(missLasting)}
	case errors.Is(err, image.ErrFormat) || errors.Is(err, imagecache.ErrTooLarge):
		return miss{http.StatusBadGateway, now.Add(missLasting)}
	}
	return miss{http.StatusBadGateway, now.Add(missBrief)}
}

// write answers with the failure, which the browser may keep as long as
// the pod does.
func (m miss) write(w http.ResponseWriter, now time.Time) {
	age := max(1, int(m.until.Sub(now)/time.Second))
	w.Header().Set("Cache-Control", "private, max-age="+strconv.Itoa(age))
	http.Error(w, "image unavailable", m.status)
}

// misses are the images that failed lately, by their cache key.
type misses struct {
	mu sync.Mutex
	m  map[string]miss
}

func (ms *misses) get(key string, now time.Time) (miss, bool) {
	ms.mu.Lock()
	defer ms.mu.Unlock()
	m, ok := ms.m[key]
	if ok && !now.Before(m.until) {
		delete(ms.m, key)
		return miss{}, false
	}
	return m, ok
}

func (ms *misses) put(key string, m miss, now time.Time) {
	ms.mu.Lock()
	defer ms.mu.Unlock()
	if ms.m == nil {
		ms.m = map[string]miss{}
	}
	if len(ms.m) >= maxMisses {
		for k, old := range ms.m {
			if !now.Before(old.until) {
				delete(ms.m, k)
			}
		}
		for k := range ms.m { // still full: forget any, so the list stays bounded
			if len(ms.m) < maxMisses {
				break
			}
			delete(ms.m, k)
		}
	}
	ms.m[key] = m
}

// imageKeep is how long a cached image stays without being asked for. The
// cache dates a file when it fetches the image and when, a day or more
// later, its server says it hasn't changed, so an image people still see
// keeps a recent date.
const imageKeep = 60 * 24 * time.Hour

// pruneImages deletes, every day, the cached images older than imageKeep.
func (s *Server) pruneImages(ctx context.Context) {
	t := time.NewTicker(24 * time.Hour)
	defer t.Stop()
	for {
		s.pruneImagesOnce()
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (s *Server) pruneImagesOnce() {
	entries, err := os.ReadDir(s.images.Dir)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			s.log.Warn("image cache", "err", err)
		}
		return
	}
	cutoff := s.now().Add(-imageKeep)
	pruned := 0
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() || info.ModTime().After(cutoff) {
			continue
		}
		path := filepath.Join(s.images.Dir, e.Name())
		if base, ok := strings.CutSuffix(path, ".v"); ok {
			// An image's validators go with it; they keep their old date
			// when its server says it hasn't changed.
			if _, err := os.Stat(base); !errors.Is(err, os.ErrNotExist) {
				continue
			}
		}
		if err := os.Remove(path); err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				s.log.Warn("image cache", "err", err)
			}
			continue
		}
		_ = os.Remove(path + ".v")
		pruned++
	}
	if pruned > 0 {
		s.log.Info("image cache pruned", "files", pruned)
	}
}
