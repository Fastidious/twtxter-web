package server

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"

	"git.mills.io/fastidious/twtxter-web/internal/api"
	"git.mills.io/fastidious/twtxter-web/internal/media"
	"git.mills.io/fastidious/twtxter-web/internal/pod"
	"git.mills.io/fastidious/twtxter-web/internal/store"
)

// Uploads: images for twts, kept in the media folder and served to anyone
// at /media/<id>.<ext>, since the feeds that show them are public; and
// avatars, kept beside the feed.

func (s *Server) uploads(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/uploads", s.forApps(s.authed(s.upload)))
	mux.HandleFunc("PUT /api/me/avatar", s.authed(s.putAvatar))
	mux.HandleFunc("DELETE /api/me/avatar", s.authed(s.deleteAvatar))
	mux.HandleFunc("GET /media/{name}", s.media)
}

// uploadLimits: each person may upload 20 images at once, then one every
// 6 seconds. Decoding and encoding an image is the pod's most expensive
// request.
type uploadLimits struct {
	mu sync.Mutex
	by map[int64]*rate.Limiter
}

func (l *uploadLimits) allow(uid int64) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.by == nil {
		l.by = map[int64]*rate.Limiter{}
	}
	lim, ok := l.by[uid]
	if !ok {
		lim = rate.NewLimiter(rate.Every(6*time.Second), 20)
		l.by[uid] = lim
	}
	return lim.Allow()
}

func (s *Server) mediaDir() string { return filepath.Join(s.cfg.DataDir, "media") }

// mediaName is an upload's file name: 26 base32 characters and its type.
var mediaName = regexp.MustCompile(`^([a-z2-7]{26})\.(jpg|png|gif)$`)

func newMediaID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b))
}

// readImage reads the "file" of a multipart upload, answering the problem
// itself when there's none or it's too large.
func (s *Server) readImage(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, api.MaxUploadBytes+64<<10)
	tooLarge := func() ([]byte, bool) {
		s.problem(w, http.StatusRequestEntityTooLarge, "too_large", "That image is too large", "Images can be up to 10 MB.")
		return nil, false
	}
	mr, err := r.MultipartReader()
	if err != nil {
		s.problem(w, http.StatusBadRequest, "no_file", "Choose an image to upload", "")
		return nil, false
	}
	for {
		part, err := mr.NextPart()
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			return tooLarge()
		}
		if err != nil {
			s.problem(w, http.StatusBadRequest, "no_file", "Choose an image to upload", "")
			return nil, false
		}
		if part.FormName() != "file" {
			continue
		}
		b, err := io.ReadAll(io.LimitReader(part, api.MaxUploadBytes+1))
		if errors.As(err, &mbe) || len(b) > api.MaxUploadBytes {
			return tooLarge()
		}
		if err != nil {
			s.problem(w, http.StatusBadRequest, "no_file", "The upload didn't finish. Try again.", "")
			return nil, false
		}
		return b, true
	}
}

// imageProblem answers why an image can't be taken.
func (s *Server) imageProblem(w http.ResponseWriter, r *http.Request, err error) {
	var me media.Error
	switch {
	case errors.Is(err, media.ErrUnsupported):
		s.problem(w, http.StatusUnsupportedMediaType, "unsupported_type", string(media.ErrUnsupported), "")
	case errors.As(err, &me):
		s.problem(w, http.StatusUnprocessableEntity, "bad_image", string(me), "")
	default:
		s.fail(w, r, err)
	}
}

func (s *Server) upload(w http.ResponseWriter, r *http.Request) {
	u := viewer(r)
	if !s.uploadLimit.allow(u.ID) {
		w.Header().Set("Retry-After", "6")
		s.problem(w, http.StatusTooManyRequests, "rate_limited", "Too many uploads", "Wait a few seconds, then try again.")
		return
	}
	b, ok := s.readImage(w, r)
	if !ok {
		return
	}
	img, err := media.Process(b)
	if err != nil {
		s.imageProblem(w, r, err)
		return
	}
	up := store.Upload{ID: newMediaID(), UserID: u.ID, Ext: img.Ext, Width: img.Width, Height: img.Height, Bytes: len(img.Data), CreatedAt: s.now().UnixMilli()}
	if err := writeFile(filepath.Join(s.mediaDir(), up.Name()), img.Data); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.st.PutUpload(r.Context(), up); err != nil {
		_ = os.Remove(filepath.Join(s.mediaDir(), up.Name()))
		s.fail(w, r, err)
		return
	}
	s.json(w, http.StatusCreated, api.Upload{ID: up.ID, URL: s.mediaURL(up), Type: img.Type, Width: img.Width, Height: img.Height})
}

func (s *Server) mediaURL(u store.Upload) string { return s.cfg.PublicURL + "/media/" + u.Name() }

// media serves an upload. Its name never changes what it is, so browsers
// and twtxt clients may keep it for good.
func (s *Server) media(w http.ResponseWriter, r *http.Request) {
	m := mediaName.FindStringSubmatch(r.PathValue("name"))
	if m == nil {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(filepath.Join(s.mediaDir(), m[0]))
	if errors.Is(err, os.ErrNotExist) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", map[string]string{"jpg": "image/jpeg", "png": "image/png", "gif": "image/gif"}[m[2]])
	h.Set("Cache-Control", "public, max-age=31536000, immutable")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	http.ServeContent(w, r, "", st.ModTime(), f)
}

// writeFile writes a file whole or not at all.
func writeFile(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".upload-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// attach turns a post's images into the lines appended to its text, and
// marks the uploads used. Each must be the author's.
func (s *Server) attach(ctx context.Context, uid int64, imgs []api.PostImage) ([]string, []string, string) {
	if len(imgs) > api.MaxImagesPerTwt {
		return nil, nil, "A twt can carry up to 4 images."
	}
	var lines, ids []string
	for _, im := range imgs {
		up, err := s.st.UploadOf(ctx, uid, im.UploadID)
		if err != nil {
			return nil, nil, "One of the images is no longer on the pod. Remove it and attach it again."
		}
		lines = append(lines, "!["+cleanAlt(im.Alt)+"]("+s.mediaURL(up)+")")
		ids = append(ids, up.ID)
	}
	return lines, ids, ""
}

// cleanAlt keeps alt text on one line and out of the Markdown's way.
func cleanAlt(alt string) string {
	alt = strings.Join(strings.Fields(alt), " ")
	alt = strings.NewReplacer("[", "(", "]", ")").Replace(alt)
	if r := []rune(alt); len(r) > api.MaxImageAltRunes {
		alt = string(r[:api.MaxImageAltRunes])
	}
	return alt
}

// sweepUploads deletes, every hour, the uploads nobody attached within a
// day.
func (s *Server) sweepUploads(ctx context.Context) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		s.sweepOnce(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (s *Server) sweepOnce(ctx context.Context) {
	old, err := s.st.UnusedUploads(ctx, s.now().Add(-24*time.Hour).UnixMilli())
	if err != nil {
		s.log.Warn("uploads", "err", err)
		return
	}
	for _, u := range old {
		if err := os.Remove(filepath.Join(s.mediaDir(), u.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
			s.log.Warn("uploads", "err", err)
			continue
		}
		_ = s.st.DeleteUpload(ctx, u.ID)
	}
}

func (s *Server) putAvatar(w http.ResponseWriter, r *http.Request) {
	u := viewer(r)
	if !s.uploadLimit.allow(u.ID) {
		w.Header().Set("Retry-After", "6")
		s.problem(w, http.StatusTooManyRequests, "rate_limited", "Too many uploads", "Wait a few seconds, then try again.")
		return
	}
	b, ok := s.readImage(w, r)
	if !ok {
		return
	}
	img, err := media.Avatar(b)
	if err != nil {
		s.imageProblem(w, r, err)
		return
	}
	s.setAvatar(w, r, img.Data, img.Ext)
}

func (s *Server) deleteAvatar(w http.ResponseWriter, r *http.Request) {
	s.setAvatar(w, r, nil, "")
}

func (s *Server) setAvatar(w http.ResponseWriter, r *http.Request, data []byte, ext string) {
	ctx := r.Context()
	u := viewer(r)
	if err := s.sync.SetAvatar(ctx, u.ID, data, ext); err != nil {
		s.fail(w, r, err)
		return
	}
	s.view.Invalidate()
	out, err := s.profile(ctx, *u)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.json(w, http.StatusOK, out)
}

// localAvatar serves the avatar a person here uploaded, from beside their
// feed, rather than through the image proxy to the pod's own address.
func (s *Server) localAvatar(w http.ResponseWriter, r *http.Request, f store.Feed) bool {
	if f.LocalUserID == 0 {
		return false
	}
	dir := s.sync.FeedDir(f.LocalUserID)
	for _, name := range pod.AvatarFiles {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil && strings.Contains(f.Avatar, "/"+name) {
			s.serveFile(w, r, filepath.Join(dir, name))
			return true
		}
	}
	return false
}
