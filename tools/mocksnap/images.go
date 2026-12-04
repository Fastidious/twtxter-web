package main

import (
	"bytes"
	"hash/fnv"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"strings"

	"github.com/lucasb-eyer/go-colorful"
)

// colorSeed is the seed of every author color: fnv32a of the lower-cased
// URL without a trailing slash (twtxter's theme.Palette.Author).
func colorSeed(url string) uint32 {
	h := fnv.New32a()
	h.Write([]byte(strings.ToLower(strings.TrimSuffix(url, "/"))))
	return h.Sum32()
}

// authorColor is the twtxter dark theme's color for a seed.
func authorColor(seed uint32) colorful.Color {
	return colorful.OkLch(0.80, 0.10, float64(seed%3600)/10).Clamped()
}

// TODO(M2): use twtxter's avatar package once it is promoted out of
// internal/media; this is a copy of media.DefaultAvatar for the mock data.
var silhouette = [8]string{
	"........",
	"...##...",
	"..####..",
	"..####..",
	"...##...",
	"........",
	".######.",
	"########",
}

func defaultAvatar(seed string, base colorful.Color) []byte {
	l, c, hue := base.OkLch()
	h32 := fnv.New32a()
	h32.Write([]byte(seed))
	bits := h32.Sum32()
	shift := float64(int(bits%41) - 20)
	from := colorful.OkLch(l*0.72, c, hue).Clamped()
	to := colorful.OkLch(l*0.52, c*0.9, hue+shift).Clamped()
	figure := colorful.OkLch(min(l*1.12+0.08, 0.96), c*0.45, hue).Clamped()
	const cell, n = 8, 8
	img := image.NewRGBA(image.Rect(0, 0, n*cell, n*cell))
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			col := from.BlendOkLab(to, float64(x+y)/float64(2*n-2))
			if silhouette[y][x] == '#' {
				col = figure
			}
			bits = bits*1664525 + 1013904223
			jitter := (float64(bits>>24)/255 - 0.5) * 0.06
			pl, pc, ph := col.OkLch()
			col = colorful.OkLch(pl+jitter, pc, ph).Clamped()
			r, g, bb := col.RGB255()
			px := color.RGBA{r, g, bb, 255}
			for dy := 0; dy < cell; dy++ {
				for dx := 0; dx < cell; dx++ {
					img.SetRGBA(x*cell+dx, y*cell+dy, px)
				}
			}
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

// frostPhoto draws a stand-in photo: frosted leaves at dawn.
func frostPhoto() []byte {
	const w, hgt = 720, 480
	img := image.NewRGBA(image.Rect(0, 0, w, hgt))
	sky := colorful.OkLch(0.86, 0.04, 230)
	ground := colorful.OkLch(0.42, 0.07, 165)
	rnd := uint32(7)
	next := func() float64 {
		rnd = rnd*1664525 + 1013904223
		return float64(rnd>>8) / float64(1<<24)
	}
	type leaf struct{ x, y, r, a float64 }
	var leaves []leaf
	for i := 0; i < 14; i++ {
		leaves = append(leaves, leaf{next() * w, hgt*0.45 + next()*hgt*0.6, 90 + next()*120, next() * math.Pi})
	}
	for y := 0; y < hgt; y++ {
		for x := 0; x < w; x++ {
			t := float64(y) / hgt
			col := sky.BlendOkLab(ground, math.Pow(t, 0.8))
			for _, lf := range leaves {
				dx, dy := float64(x)-lf.x, float64(y)-lf.y
				rx := dx*math.Cos(lf.a) + dy*math.Sin(lf.a)
				ry := -dx*math.Sin(lf.a) + dy*math.Cos(lf.a)
				d := (rx*rx)/(lf.r*lf.r) + (ry*ry)/(lf.r*lf.r*0.18)
				if d < 1 {
					vein := math.Abs(ry) < 2.5
					leafCol := colorful.OkLch(0.48+0.12*(1-d), 0.08, 160+20*lf.a)
					if vein {
						leafCol = colorful.OkLch(0.82, 0.03, 200)
					}
					col = leafCol
				}
			}
			// Frost: sparse bright speckles, denser at the bottom.
			if next() < 0.02+0.05*t {
				col = col.BlendOkLab(colorful.OkLch(0.97, 0.02, 220), 0.7)
			}
			r, g, b := col.Clamped().RGB255()
			img.SetRGBA(x, y, color.RGBA{r, g, b, 255})
		}
	}
	var b bytes.Buffer
	_ = jpeg.Encode(&b, img, &jpeg.Options{Quality: 72})
	return b.Bytes()
}
