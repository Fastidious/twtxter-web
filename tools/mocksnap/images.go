package main

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"

	"github.com/lucasb-eyer/go-colorful"

	"git.mills.io/fastidious/twtxter/avatar"
	"git.mills.io/fastidious/twtxter/twtxt"
)

// authorColor is the twtxter dark theme's color for a seed.
func authorColor(seed uint32) colorful.Color {
	return colorful.OkLch(0.80, 0.10, float64(seed%3600)/10).Clamped()
}

// defaultAvatar is the avatar twtxter draws for a feed without one, as a
// PNG: seeded, as there, by the normalized feed URL.
func defaultAvatar(url string, base colorful.Color) []byte {
	var b bytes.Buffer
	_ = png.Encode(&b, avatar.DefaultAvatar(twtxt.NormalizeFeedURL(url), base))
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

// videoStill draws a stand-in for a video's still: a meadow, a tree and a
// low sun, 16:9 inside YouTube's 4:3 with its black bars.
func videoStill() []byte {
	const w, hgt, bar = 480, 360, 45
	img := image.NewRGBA(image.Rect(0, 0, w, hgt))
	sky, haze := colorful.OkLch(0.78, 0.09, 235), colorful.OkLch(0.93, 0.06, 85)
	near, far := colorful.OkLch(0.62, 0.15, 135), colorful.OkLch(0.74, 0.12, 125)
	sun := colorful.OkLch(0.97, 0.08, 95)
	bark, leaves := colorful.OkLch(0.38, 0.05, 55), colorful.OkLch(0.50, 0.13, 145)
	for y := 0; y < hgt; y++ {
		for x := 0; x < w; x++ {
			if y < bar || y >= hgt-bar {
				img.SetRGBA(x, y, color.RGBA{0, 0, 0, 255})
				continue
			}
			fx, fy := float64(x), float64(y)
			col := sky.BlendOkLab(haze, math.Pow((fy-bar)/(hgt-2*bar), 1.4))
			if d := math.Hypot(fx-370, fy-120); d < 26 {
				col = sun
			} else if d < 60 {
				col = col.BlendOkLab(sun, 0.5*(1-(d-26)/34))
			}
			if fy > 205+14*math.Sin(fx/70) {
				col = far
			}
			if fy > 240+18*math.Sin(fx/55+2) {
				col = near.BlendOkLab(far, 0.25*math.Max(0, math.Sin(fx/9)*math.Sin(fy/7)))
			}
			if fx > 128 && fx < 142 && fy > 150 && fy < 250 {
				col = bark
			}
			if math.Hypot(fx-135, fy-135)+6*math.Sin(math.Atan2(fy-135, fx-135)*7) < 58 {
				col = leaves.BlendOkLab(near, 0.3*math.Max(0, (fy-135)/58))
			}
			r, g, b := col.Clamped().RGB255()
			img.SetRGBA(x, y, color.RGBA{r, g, b, 255})
		}
	}
	var b bytes.Buffer
	_ = jpeg.Encode(&b, img, &jpeg.Options{Quality: 80})
	return b.Bytes()
}
