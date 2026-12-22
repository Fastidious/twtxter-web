package server

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"git.mills.io/fastidious/twtxter-web/internal/api"
	"git.mills.io/fastidious/twtxter-web/internal/media/mediatest"
)

// send uploads a file as the composer does, as multipart/form-data.
func (b *browser) send(method, path, name string, data []byte, out any) (int, api.Problem) {
	b.p.t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("file", name)
	_, _ = fw.Write(data)
	_ = mw.Close()
	req, _ := http.NewRequest(method, b.p.srv.URL+path, &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	res, err := b.c.Do(req)
	if err != nil {
		b.p.t.Fatal(err)
	}
	defer res.Body.Close()
	var prob api.Problem
	if res.StatusCode >= 400 {
		_ = json.NewDecoder(res.Body).Decode(&prob)
	} else if out != nil {
		_ = json.NewDecoder(res.Body).Decode(out)
	}
	return res.StatusCode, prob
}

// A photo from a phone, posted from the composer: upright, without its
// EXIF, in the twt and the feed, and kept.
func TestUploads(t *testing.T) {
	p, _, clk, people := syncPod(t)
	ada, bob := people["ada"], people["bob"]
	phone := mediatest.WithExif(mediatest.Photo(400, 300), binary.BigEndian, 6)

	var up api.Upload
	if code, prob := ada.send("POST", "/api/uploads", "IMG_0042.JPG", phone, &up); code != 201 {
		t.Fatalf("upload: %d %v", code, prob)
	}
	if up.Type != "image/jpeg" || up.Width != 300 || up.Height != 400 || !strings.HasPrefix(up.URL, "http://pod.test/media/") {
		t.Fatalf("upload: %+v", up)
	}
	name := strings.TrimPrefix(up.URL, "http://pod.test/media/")

	// Anyone may fetch it: it's in a public feed.
	code, hdr, body := p.get("/media/" + name)
	if code != 200 || hdr.Get("Content-Type") != "image/jpeg" || !strings.Contains(hdr.Get("Cache-Control"), "immutable") {
		t.Fatalf("GET /media: %d %v", code, hdr)
	}
	for _, leak := range []string{"Exif", "PhoneMaker"} {
		if strings.Contains(body, leak) {
			t.Errorf("the served image has %q", leak)
		}
	}
	img, err := jpeg.Decode(strings.NewReader(body))
	if err != nil || img.Bounds().Dx() != 300 || img.Bounds().Dy() != 400 {
		t.Fatalf("served image: %v %v", img.Bounds(), err)
	}
	if code, _, _ := p.get("/media/" + strings.Repeat("a", 26) + ".jpg"); code != 404 {
		t.Errorf("unknown media: %d", code)
	}
	if code, _, _ := p.get("/media/..%2Fpod.db"); code != 404 {
		t.Errorf("a path out of the media folder: %d", code)
	}

	// Posted with alt text: on a line of its own, its size known.
	tw := ada.post(api.PostRequest{Text: "Morning [walk]", Images: []api.PostImage{{UploadID: up.ID, Alt: "The [lake]\nat dawn"}}})
	wantLine := "![The (lake) at dawn](" + up.URL + ")"
	if !strings.HasSuffix(tw.Raw, " "+wantLine) || !strings.HasPrefix(tw.Raw, "Morning [walk]") {
		t.Errorf("raw: %q", tw.Raw)
	}
	var shown *api.Inline
	for _, b := range tw.Body {
		for i := range b.C {
			if b.C[i].T == "img" {
				shown = &b.C[i]
			}
		}
	}
	if shown == nil || shown.Src != "/media/"+name || shown.Width != 300 || shown.Height != 400 || shown.Alt != "The (lake) at dawn" {
		t.Errorf("image in the twt: %+v", shown)
	}
	if _, feed := p.served("ada"); !strings.Contains(feed, wantLine) {
		t.Errorf("the feed lacks the image line:\n%s", feed)
	}

	// Only by its owner, and four at most.
	if code, prob := bob.do("POST", "/api/twts", api.PostRequest{Text: "mine now", Images: []api.PostImage{{UploadID: up.ID}}}, nil); code != 422 || prob.Code != "bad_images" {
		t.Errorf("bob attaching ada's upload: %d %v", code, prob)
	}
	five := make([]api.PostImage, 5)
	for i := range five {
		five[i].UploadID = up.ID
	}
	if code, prob := ada.do("POST", "/api/twts", api.PostRequest{Text: "many", Images: five}, nil); code != 422 || prob.Code != "bad_images" {
		t.Errorf("five images: %d %v", code, prob)
	}
	// An image alone is a twt.
	var up2 api.Upload
	ada.send("POST", "/api/uploads", "b.jpg", mediatest.Photo(64, 64), &up2)
	if tw := ada.post(api.PostRequest{Images: []api.PostImage{{UploadID: up2.ID}}}); tw.Raw != "![]("+up2.URL+")" {
		t.Errorf("image only: %q", tw.Raw)
	}

	// What isn't an image, or is too much of one.
	for _, tc := range []struct {
		name   string
		data   []byte
		status int
		code   string
	}{
		{"notes.txt", []byte("just some text, really"), 415, "unsupported_type"},
		{"huge.jpg", append(mediatest.Photo(8, 8), make([]byte, api.MaxUploadBytes)...), 413, "too_large"},
		{"cut.jpg", mediatest.Photo(200, 200)[:600], 422, "bad_image"},
	} {
		if code, prob := ada.send("POST", "/api/uploads", tc.name, tc.data, nil); code != tc.status || prob.Code != tc.code {
			t.Errorf("%s: %d %v, want %d %s", tc.name, code, prob, tc.status, tc.code)
		}
	}
	if code, prob := ada.do("POST", "/api/uploads", map[string]string{"file": "x"}, nil); code != 400 || prob.Code != "no_file" {
		t.Errorf("no file: %d %v", code, prob)
	}

	// An upload nobody attached is gone after a day; attached ones stay.
	var stray api.Upload
	ada.send("POST", "/api/uploads", "stray.jpg", mediatest.Photo(32, 32), &stray)
	clk.add(25 * time.Hour)
	p.s.sweepOnce(context.Background())
	strayName := strings.TrimPrefix(stray.URL, "http://pod.test/media/")
	if _, err := os.Stat(filepath.Join(p.dir, "media", strayName)); !os.IsNotExist(err) {
		t.Errorf("the unattached upload is still there: %v", err)
	}
	if code, _, _ := p.get("/media/" + name); code != 200 {
		t.Errorf("the attached upload was swept: %d", code)
	}
}

// An avatar, uploaded: beside the feed, named in it, and shown by the pod
// without fetching its own address.
func TestAvatarUpload(t *testing.T) {
	p, _, clk, people := syncPod(t)
	ada := people["ada"]
	var pr api.Profile
	if code, prob := ada.send("PUT", "/api/me/avatar", "me.jpg", mediatest.WithExif(mediatest.Photo(600, 400), binary.BigEndian, 6), &pr); code != 200 {
		t.Fatalf("avatar: %d %v", code, prob)
	}
	if !strings.HasPrefix(pr.Avatar, "/av/") {
		t.Fatalf("profile avatar: %q", pr.Avatar)
	}
	f, _ := p.served("ada")
	av := f.Meta.Get("avatar")
	if !strings.HasPrefix(av, "http://pod.test/~ada/avatar.jpg?v=") {
		t.Fatalf("# avatar = %q", av)
	}
	code, hdr, body := p.get("/~ada/avatar.jpg")
	img, err := jpeg.Decode(strings.NewReader(body))
	if code != 200 || hdr.Get("Content-Type") != "image/jpeg" || err != nil || img.Bounds().Dx() != 400 || img.Bounds().Dy() != 400 {
		t.Fatalf("GET /~ada/avatar.jpg: %d %v %v", code, hdr.Get("Content-Type"), err)
	}
	// Smaller, for a twt's unfurl.
	code, hdr, body = p.get("/~ada/avatar?s=128")
	if img, err := jpeg.Decode(strings.NewReader(body)); code != 200 || hdr.Get("Content-Type") != "image/jpeg" || err != nil || img.Bounds().Dx() != 128 || img.Bounds().Dy() != 128 {
		t.Errorf("GET /~ada/avatar?s=128: %d %v %v", code, hdr.Get("Content-Type"), err)
	}
	if s := ada.session(); s.User.Feed.Avatar != pr.Avatar {
		t.Errorf("session avatar %q, profile %q", s.User.Feed.Avatar, pr.Avatar)
	}
	res, err := ada.c.Get(p.srv.URL + pr.Avatar)
	if err != nil || res.StatusCode != 200 || res.Header.Get("Content-Type") != "image/jpeg" {
		t.Fatalf("GET %s: %v %v", pr.Avatar, res.StatusCode, err)
	}
	res.Body.Close()

	// A transparent PNG replaces it, as avatar.png: avatar.jpg goes.
	clear := image.NewNRGBA(image.Rect(0, 0, 50, 50))
	clear.Set(10, 10, color.NRGBA{200, 0, 0, 255})
	var pngData bytes.Buffer
	_ = png.Encode(&pngData, clear)
	if code, prob := ada.send("PUT", "/api/me/avatar", "me.png", pngData.Bytes(), &pr); code != 200 {
		t.Fatalf("second avatar: %d %v", code, prob)
	}
	if f, _ := p.served("ada"); !strings.Contains(f.Meta.Get("avatar"), "/~ada/avatar.png?v=") {
		t.Errorf("# avatar = %q", f.Meta.Get("avatar"))
	}
	if code, _, _ := p.get("/~ada/avatar.jpg"); code != 404 {
		t.Errorf("the old avatar.jpg: %d", code)
	}
	if code, hdr, _ := p.get("/~ada/avatar.png"); code != 200 || hdr.Get("Content-Type") != "image/png" {
		t.Errorf("avatar.png: %d %s", code, hdr.Get("Content-Type"))
	}

	// The same image again, over itself or after a removal, is a new
	// address in the feed and on the pod: readers may have kept something
	// else under the old one.
	seen := map[string]bool{pr.Avatar: true}
	f, _ = p.served("ada")
	seen[f.Meta.Get("avatar")] = true
	for _, removed := range []bool{false, true} {
		if removed {
			if code, prob := ada.do("DELETE", "/api/me/avatar", nil, nil); code != 200 {
				t.Fatalf("remove: %d %v", code, prob)
			}
		}
		clk.add(time.Second)
		if code, prob := ada.send("PUT", "/api/me/avatar", "me.png", pngData.Bytes(), &pr); code != 200 {
			t.Fatalf("the same avatar again: %d %v", code, prob)
		}
		f, _ := p.served("ada")
		for _, u := range []string{f.Meta.Get("avatar"), pr.Avatar} {
			if u == "" || seen[u] {
				t.Errorf("the same avatar again (removed first: %v) is at %q, want a new address", removed, u)
			}
			seen[u] = true
		}
	}

	// Removed: the file, the line, the profile's.
	pr = api.Profile{}
	if code, prob := ada.do("DELETE", "/api/me/avatar", nil, &pr); code != 200 || pr.Avatar != "" {
		t.Fatalf("remove: %d %v %q", code, prob, pr.Avatar)
	}
	if f, _ := p.served("ada"); f.Meta.Get("avatar") != "" {
		t.Errorf("# avatar still there: %q", f.Meta.Get("avatar"))
	}
	if code, _, _ := p.get("/~ada/avatar.png"); code != 404 {
		t.Errorf("avatar file after removal: %d", code)
	}
}
