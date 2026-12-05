package media

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/color/palette"
	"image/gif"
	"image/jpeg"
	"image/png"
	"math/rand/v2"
	"testing"

	"git.mills.io/fastidious/twtxter-web/internal/media/mediatest"
)

var (
	red  = mediatest.Red
	blue = mediatest.Blue
)

func photo(_ *testing.T, w, h int) []byte { return mediatest.Photo(w, h) }

var withExif = mediatest.WithExif

func near(c color.Color, want color.NRGBA) bool {
	r, g, b, _ := c.RGBA()
	d := func(a uint32, b uint8) bool { x := int(a>>8) - int(b); return x > -40 && x < 40 }
	return d(r, want.R) && d(g, want.G) && d(b, want.B)
}

// A phone photo, taken sideways (orientation 6) with its position in it,
// comes out upright and with nothing but its pixels.
func TestPhonePhoto(t *testing.T) {
	src := withExif(photo(t, 400, 300), binary.BigEndian, 6)
	if orientation(src) != 6 {
		t.Fatalf("orientation = %d", orientation(src))
	}
	out, err := Process(src)
	if err != nil {
		t.Fatal(err)
	}
	if out.Type != "image/jpeg" || out.Width != 300 || out.Height != 400 {
		t.Fatalf("got %s %dx%d, want image/jpeg 300x400", out.Type, out.Width, out.Height)
	}
	img, err := jpeg.Decode(bytes.NewReader(out.Data))
	if err != nil {
		t.Fatal(err)
	}
	// A quarter turn clockwise: the red top-left corner is now top-right.
	if !near(img.At(290, 10), red) || !near(img.At(10, 10), blue) {
		t.Errorf("not turned: top-left %v, top-right %v", img.At(10, 10), img.At(290, 10))
	}
	for _, leak := range []string{"Exif", "PhoneMaker", "\xFF\xE1"} {
		if bytes.Contains(out.Data, []byte(leak)) {
			t.Errorf("the stored file still has %q", leak)
		}
	}
}

func TestOrientations(t *testing.T) {
	// A 3×2 image: where its corners land for each orientation.
	img := image.NewNRGBA(image.Rect(0, 0, 3, 2))
	tl, tr := color.NRGBA{1, 0, 0, 255}, color.NRGBA{2, 0, 0, 255}
	img.Set(0, 0, tl)
	img.Set(2, 0, tr)
	for o, want := range map[int][2]image.Point{ // where tl and tr go
		1: {{0, 0}, {2, 0}},
		2: {{2, 0}, {0, 0}},
		3: {{2, 1}, {0, 1}},
		4: {{0, 1}, {2, 1}},
		5: {{0, 0}, {0, 2}},
		6: {{1, 0}, {1, 2}},
		7: {{1, 2}, {1, 0}},
		8: {{0, 2}, {0, 0}},
	} {
		got := orient(img, o)
		if got.At(want[0].X, want[0].Y) != tl || got.At(want[1].X, want[1].Y) != tr {
			t.Errorf("orientation %d: corners not at %v", o, want)
		}
		if b := got.Bounds(); (o >= 5) != (b.Dx() == 2) {
			t.Errorf("orientation %d: %v", o, b)
		}
	}
	// Little-endian EXIF, and every value.
	for o := uint16(1); o <= 8; o++ {
		if got := orientation(withExif(photo(t, 8, 8), binary.LittleEndian, o)); got != int(o) {
			t.Errorf("little-endian %d: read %d", o, got)
		}
	}
}

// Broken EXIF never fails an upload: it's read as "as stored".
func TestOrientationBroken(t *testing.T) {
	good := withExif(photo(t, 8, 8), binary.BigEndian, 6)
	for i := 4; i < 40; i++ {
		b := append([]byte{}, good[:i]...)
		_ = orientation(b)
		c := append([]byte{}, good...)
		c[i] ^= 0xFF
		_ = orientation(c)
	}
	if orientation([]byte("not a jpeg")) != 1 || orientation(nil) != 1 {
		t.Error("not a JPEG: want 1")
	}
}

func FuzzOrientation(f *testing.F) {
	f.Add([]byte{0xFF, 0xD8, 0xFF, 0xE1, 0, 8, 'E', 'x', 'i', 'f', 0, 0})
	f.Fuzz(func(t *testing.T, b []byte) {
		if o := orientation(b); o < 1 || o > 8 {
			t.Fatalf("orientation %d", o)
		}
	})
}

func encodePNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestKinds(t *testing.T) {
	// Transparency stays a PNG.
	clear := image.NewNRGBA(image.Rect(0, 0, 50, 50))
	clear.Set(1, 1, red)
	if out, err := Process(encodePNG(t, clear)); err != nil || out.Type != "image/png" {
		t.Errorf("transparent PNG: %s %v", out.Type, err)
	}
	// A flat screenshot stays a PNG; a photo saved as PNG becomes a JPEG.
	flat := image.NewNRGBA(image.Rect(0, 0, 1200, 800))
	for i := range flat.Pix {
		flat.Pix[i] = 255
	}
	if out, err := Process(encodePNG(t, flat)); err != nil || out.Type != "image/png" {
		t.Errorf("screenshot: %s %v", out.Type, err)
	}
	noisy := image.NewNRGBA(image.Rect(0, 0, 1200, 900))
	r := rand.New(rand.NewPCG(1, 2))
	for i := range noisy.Pix {
		noisy.Pix[i] = byte(r.IntN(256))
		if i%4 == 3 {
			noisy.Pix[i] = 255
		}
	}
	if out, err := Process(encodePNG(t, noisy)); err != nil || out.Type != "image/jpeg" {
		t.Errorf("photo as PNG: %s %v", out.Type, err)
	}
	// Too big on a side: scaled to MaxSide.
	if out, err := Process(photo(t, 4000, 1000)); err != nil || out.Width != MaxSide || out.Height != 512 {
		t.Errorf("large photo: %dx%d %v", out.Width, out.Height, err)
	}
}

func frames(n, w, h int) []byte {
	g := &gif.GIF{LoopCount: 0}
	for i := range n {
		f := image.NewPaletted(image.Rect(0, 0, w, h), palette.Plan9)
		f.SetColorIndex(i%w, 0, 3)
		g.Image = append(g.Image, f)
		g.Delay = append(g.Delay, 10)
	}
	var buf bytes.Buffer
	_ = gif.EncodeAll(&buf, g)
	return buf.Bytes()
}

func TestGIF(t *testing.T) {
	out, err := Process(frames(3, 40, 30))
	if err != nil || out.Type != "image/gif" {
		t.Fatalf("animated: %s %v", out.Type, err)
	}
	g, err := gif.DecodeAll(bytes.NewReader(out.Data))
	if err != nil || len(g.Image) != 3 || g.Delay[1] != 10 {
		t.Errorf("animated GIF lost its frames: %v", err)
	}
	if _, err := Process(frames(2, 2100, 10)); err == nil {
		t.Error("an animated GIF wider than MaxSide was taken")
	}
	if _, err := Process(frames(MaxFrames+1, 4, 4)); err == nil {
		t.Error("too many frames were taken")
	}
	// One frame is a still image.
	if out, err := Process(frames(1, 40, 30)); err != nil || out.Type != "image/png" {
		t.Errorf("one-frame GIF: %s %v", out.Type, err)
	}
}

func TestRefused(t *testing.T) {
	if _, err := Process([]byte("hello, not an image at all")); !errors.Is(err, ErrUnsupported) {
		t.Errorf("text: %v", err)
	}
	if _, err := Process([]byte("<svg xmlns='http://www.w3.org/2000/svg'></svg>")); !errors.Is(err, ErrUnsupported) {
		t.Errorf("SVG: %v", err)
	}
	// A PNG header claiming 20000×20000: refused before it's decoded.
	bomb := encodePNG(t, image.NewGray(image.Rect(0, 0, 1, 1)))
	binary.BigEndian.PutUint32(bomb[16:], 20000)
	binary.BigEndian.PutUint32(bomb[20:], 20000)
	binary.BigEndian.PutUint32(bomb[29:], crc32.ChecksumIEEE(bomb[12:29])) // the IHDR's
	if _, err := Process(bomb); !errors.Is(err, ErrTooLarge) {
		t.Errorf("decompression bomb: %v", err)
	}
	cut := photo(t, 100, 100)
	if _, err := Process(cut[:len(cut)/3]); !errors.Is(err, ErrBadImage) {
		t.Errorf("truncated JPEG: %v", err)
	}
}

func TestAvatar(t *testing.T) {
	for _, tc := range []struct{ w, h, side int }{{300, 200, 200}, {1000, 800, AvatarSide}, {48, 48, 48}} {
		out, err := Avatar(photo(t, tc.w, tc.h))
		if err != nil || out.Width != tc.side || out.Height != tc.side {
			t.Errorf("%dx%d: %dx%d %v", tc.w, tc.h, out.Width, out.Height, err)
		}
	}
	// Turned before it's cropped.
	out, err := Avatar(withExif(photo(t, 400, 300), binary.BigEndian, 6))
	if err != nil {
		t.Fatal(err)
	}
	img, _ := jpeg.Decode(bytes.NewReader(out.Data))
	if bytes.Contains(out.Data, []byte("PhoneMaker")) || img == nil {
		t.Error("avatar kept EXIF, or isn't a JPEG")
	}
}
