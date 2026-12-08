package server

import (
	"bytes"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"git.mills.io/fastidious/twtxter-web/internal/config"
)

// An image that fails is remembered: readers who come back to it get the
// failure, which their browser may keep, without the pod asking the
// image's server again until the failure is old.
func TestImageMisses(t *testing.T) {
	p := newPod(t, t.TempDir(), func(c *config.Config) { c.Fetch.AllowPrivate = []string{"127.0.0.0/8"} })
	clk := &clock{t: time.Now().Truncate(time.Second)}
	p.s.now = clk.now

	var buf bytes.Buffer
	_ = png.Encode(&buf, image.NewGray(image.Rect(0, 0, 4, 4)))
	var mu sync.Mutex
	hits := map[string]int{}
	flaky := http.StatusInternalServerError
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits[r.URL.Path]++
		status := flaky
		mu.Unlock()
		switch r.URL.Path {
		case "/gone.png":
			http.NotFound(w, r)
		case "/page.png":
			_, _ = w.Write([]byte("<html>not an image</html>"))
		case "/flaky.png":
			if status != http.StatusOK {
				w.WriteHeader(status)
				return
			}
			_, _ = w.Write(buf.Bytes())
		}
	}))
	defer origin.Close()
	hit := func(path string) int { mu.Lock(); defer mu.Unlock(); return hits[path] }

	get := func(path string, wantStatus int, wantCache string) {
		t.Helper()
		src := origin.URL + path
		res, err := http.Get(p.srv.URL + "/img?u=" + url.QueryEscape(src) + "&s=" + p.s.sign(src))
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != wantStatus || res.Header.Get("Cache-Control") != wantCache {
			t.Fatalf("%s: %d %q, want %d %q", path, res.StatusCode, res.Header.Get("Cache-Control"), wantStatus, wantCache)
		}
	}

	// Gone at its server: a 404, for an hour.
	get("/gone.png", 404, "private, max-age=3600")
	clk.add(59 * time.Minute)
	get("/gone.png", 404, "private, max-age=60")
	if n := hit("/gone.png"); n != 1 {
		t.Errorf("a gone image was fetched %d times within the hour", n)
	}
	clk.add(time.Minute)
	get("/gone.png", 404, "private, max-age=3600")
	if n := hit("/gone.png"); n != 2 {
		t.Errorf("a gone image was fetched %d times, want it asked again after the hour", n)
	}

	// Not an image the pod can draw: as lasting, but the pod's failure.
	get("/page.png", 502, "private, max-age=3600")
	get("/page.png", 502, "private, max-age=3600")
	if n := hit("/page.png"); n != 1 {
		t.Errorf("an unreadable image was fetched %d times", n)
	}

	// A server error may pass: five minutes, then the image is asked for
	// again, and shown once it's back.
	get("/flaky.png", 502, "private, max-age=300")
	get("/flaky.png", 502, "private, max-age=300")
	if n := hit("/flaky.png"); n != 1 {
		t.Errorf("a failing image was fetched %d times within five minutes", n)
	}
	mu.Lock()
	flaky = http.StatusOK
	mu.Unlock()
	clk.add(5 * time.Minute)
	get("/flaky.png", 200, "private, max-age=86400")
}

// The list of misses stays bounded, forgetting expired ones first.
func TestMissesBounded(t *testing.T) {
	now := time.Now()
	var ms misses
	for i := range maxMisses {
		until := now.Add(time.Hour)
		if i%2 == 0 {
			until = now.Add(-time.Second)
		}
		ms.put("k"+itoa(int64(i)), miss{502, until}, now)
	}
	ms.put("new", miss{404, now.Add(time.Hour)}, now)
	if len(ms.m) != maxMisses/2+1 {
		t.Errorf("after pruning: %d misses, want %d", len(ms.m), maxMisses/2+1)
	}
	if _, ok := ms.get("k1", now); !ok {
		t.Error("a current miss was dropped while expired ones remained")
	}
	for i := range maxMisses {
		ms.put("more"+itoa(int64(i)), miss{502, now.Add(time.Hour)}, now)
	}
	if len(ms.m) > maxMisses {
		t.Errorf("%d misses, bounded at %d", len(ms.m), maxMisses)
	}
	if _, ok := ms.get("k0", now); ok {
		t.Error("an expired miss was still answered")
	}
}

// Cached images nobody asked for in 60 days are deleted with their
// validators; recent ones stay, and so do the validators of an image its
// server lately said was unchanged, which keep their first date.
func TestPruneImages(t *testing.T) {
	p := newPod(t, t.TempDir())
	clk := &clock{t: time.Now().Truncate(time.Second)}
	p.s.now = clk.now
	dir := p.s.images.Dir
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name string, age time.Duration) {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		when := clk.now().Add(-age)
		if err := os.Chtimes(path, when, when); err != nil {
			t.Fatal(err)
		}
	}
	const day = 24 * time.Hour
	write("old", 61*day)
	write("old.v", 61*day)
	write("seen", 3*day)
	write("seen.v", 90*day)
	write("orphan.v", 61*day)
	write(".tmp-123", 61*day)
	write("young", 59*day)

	p.s.pruneImagesOnce()
	var left []string
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		left = append(left, e.Name())
	}
	if got, want := strings.Join(left, " "), "seen seen.v young"; got != want {
		t.Errorf("left %q, want %q", got, want)
	}
}
