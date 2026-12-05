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
	"strings"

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
func square(img image.Image) image.Image {
	b := img.Bounds()
	side := min(b.Dx(), b.Dy())
	crop := image.Rect(0, 0, side, side).Add(b.Min).Add(image.Pt((b.Dx()-side)/2, (b.Dy()-side)/2))
	out := min(side, avatarSide)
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
		http.Error(w, "image unavailable", http.StatusBadGateway)
		return
	}
	img := v.(rendered)
	h := w.Header()
	h.Set("Content-Type", img.kind)
	h.Set("Cache-Control", "private, max-age=86400")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	_, _ = w.Write(img.body)
}
