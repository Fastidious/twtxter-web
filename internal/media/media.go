// Package media turns the images people upload into what the pod serves:
// turned the way they're meant to be seen, at most MaxSide pixels a side,
// and encoded again by the pod, so nothing of the original file but its
// pixels goes out: no EXIF, no GPS position, no camera serial, nothing a
// crafted file hid in its metadata.
package media

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/gif"
	"image/jpeg"
	"image/png"
	"net/http"

	xdraw "golang.org/x/image/draw"

	"git.mills.io/fastidious/twtxter/imagecache"
)

// Limits on what's stored.
const (
	// MaxSide is the most pixels an image keeps on its long side.
	MaxSide = 2048
	// MaxFrames and MaxGIFPixels bound an animated GIF: its frames, and
	// its frames' pixels together.
	MaxFrames    = 300
	MaxGIFPixels = 120_000_000
	// AvatarSide is an avatar's side, cropped square.
	AvatarSide = 400
	// keepPNG is the largest an opaque image may be as a PNG before it's
	// stored as a JPEG instead: screenshots stay sharp, photos stay small.
	keepPNG = 1536 << 10
)

// Error is why an image can't be taken, said to the person uploading it.
type Error string

func (e Error) Error() string { return string(e) }

// Errors.
const (
	ErrUnsupported Error = "Only JPEG, PNG, GIF and WebP images can be uploaded."
	ErrTooLarge    Error = "That image has too many pixels: up to 40 megapixels."
	ErrBadImage    Error = "That image can't be read: the file may be damaged."
)

// Image is an encoded image, ready to store.
type Image struct {
	Data          []byte
	Type          string // image/jpeg, image/png or image/gif
	Ext           string // jpg, png or gif
	Width, Height int
}

// Sniff returns the type of an uploaded file from its bytes, or "" for one
// the pod doesn't take.
func Sniff(b []byte) string {
	t := http.DetectContentType(b)
	switch t {
	case "image/jpeg", "image/png", "image/gif", "image/webp":
		return t
	}
	return ""
}

// Process makes an upload into the image the pod serves.
func Process(b []byte) (Image, error) {
	kind := Sniff(b)
	if kind == "" {
		return Image{}, ErrUnsupported
	}
	if _, _, err := imagecache.Config(b); err != nil {
		if errors.Is(err, imagecache.ErrTooLarge) {
			return Image{}, ErrTooLarge
		}
		return Image{}, ErrBadImage
	}
	if kind == "image/gif" {
		if g, err := gif.DecodeAll(bytes.NewReader(b)); err == nil && len(g.Image) > 1 {
			return animated(g)
		}
	}
	img, err := imagecache.Decode(b, MaxSide)
	if err != nil {
		return Image{}, ErrBadImage
	}
	if kind == "image/jpeg" {
		img = orient(img, orientation(b))
	}
	return still(img, kind == "image/jpeg")
}

// Avatar makes an upload into an avatar: its middle square, at most
// AvatarSide wide, turned the right way.
func Avatar(b []byte) (Image, error) {
	kind := Sniff(b)
	if kind == "" {
		return Image{}, ErrUnsupported
	}
	if _, _, err := imagecache.Config(b); err != nil {
		if errors.Is(err, imagecache.ErrTooLarge) {
			return Image{}, ErrTooLarge
		}
		return Image{}, ErrBadImage
	}
	img, err := imagecache.Decode(b, 0)
	if err != nil {
		return Image{}, ErrBadImage
	}
	if kind == "image/jpeg" {
		img = orient(img, orientation(b))
	}
	bd := img.Bounds()
	side := min(bd.Dx(), bd.Dy())
	crop := image.Rect(0, 0, side, side).Add(bd.Min).Add(image.Pt((bd.Dx()-side)/2, (bd.Dy()-side)/2))
	out := min(side, AvatarSide)
	dst := image.NewNRGBA(image.Rect(0, 0, out, out))
	var scaler xdraw.Interpolator = xdraw.CatmullRom
	if out == side {
		scaler = xdraw.NearestNeighbor // pixel art keeps its pixels
	}
	scaler.Scale(dst, dst.Bounds(), img, crop, draw.Src, nil)
	return still(dst, kind == "image/jpeg")
}

// still encodes one frame: a JPEG for a photo, a PNG for an image with
// transparency or a small flat one such as a screenshot.
func still(img image.Image, photo bool) (Image, error) {
	b := img.Bounds()
	out := Image{Width: b.Dx(), Height: b.Dy()}
	if !photo || !opaque(img) {
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			return Image{}, fmt.Errorf("media: %w", err)
		}
		if !opaque(img) || buf.Len() <= keepPNG {
			out.Data, out.Type, out.Ext = buf.Bytes(), "image/png", "png"
			return out, nil
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85}); err != nil {
		return Image{}, fmt.Errorf("media: %w", err)
	}
	out.Data, out.Type, out.Ext = buf.Bytes(), "image/jpeg", "jpg"
	return out, nil
}

func opaque(img image.Image) bool {
	if o, ok := img.(interface{ Opaque() bool }); ok {
		return o.Opaque()
	}
	return false
}

// animated keeps an animated GIF moving, within limits, encoded again:
// its frames, delays and loop count, without its comments and extensions.
func animated(g *gif.GIF) (Image, error) {
	w, h := g.Config.Width, g.Config.Height
	if w > MaxSide || h > MaxSide {
		return Image{}, Error(fmt.Sprintf("Animated GIFs can be up to %d pixels on a side.", MaxSide))
	}
	if len(g.Image) > MaxFrames {
		return Image{}, Error(fmt.Sprintf("Animated GIFs can have up to %d frames.", MaxFrames))
	}
	var px int64
	for _, f := range g.Image {
		px += int64(f.Rect.Dx()) * int64(f.Rect.Dy())
	}
	if px > MaxGIFPixels {
		return Image{}, ErrTooLarge
	}
	out := &gif.GIF{Image: g.Image, Delay: g.Delay, LoopCount: g.LoopCount, Disposal: g.Disposal, Config: g.Config, BackgroundIndex: g.BackgroundIndex}
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, out); err != nil {
		return Image{}, ErrBadImage
	}
	return Image{Data: buf.Bytes(), Type: "image/gif", Ext: "gif", Width: w, Height: h}, nil
}
