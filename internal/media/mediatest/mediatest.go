// Package mediatest makes images for tests: a phone photo with the EXIF
// a phone writes, orientation and position included.
package mediatest

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
)

// Red and Blue are a Photo's colors.
var (
	Red  = color.NRGBA{220, 30, 30, 255}
	Blue = color.NRGBA{30, 30, 220, 255}
)

// Photo is a w×h JPEG, blue but for a red square in its top-left corner.
func Photo(w, h int) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := Blue
			if x < w/4 && y < h/4 {
				c = Red
			}
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 95}); err != nil {
		panic(err)
	}
	return buf.Bytes()
}

// WithExif puts an APP1 EXIF segment after the JPEG's SOI, as a phone
// writes it: an orientation, the camera's make ("PhoneMaker"), and where
// it was taken.
func WithExif(jpg []byte, bo binary.ByteOrder, o uint16) []byte {
	var t bytes.Buffer
	put16 := func(v uint16) { _ = binary.Write(&t, bo, v) }
	put32 := func(v uint32) { _ = binary.Write(&t, bo, v) }
	if bo == binary.BigEndian {
		t.WriteString("MM")
	} else {
		t.WriteString("II")
	}
	put16(42)
	put32(8)
	// IFD0 at 8: three entries, ending at 50.
	put16(3)
	put16(0x0112) // Orientation, SHORT
	put16(3)
	put32(1)
	put16(o)
	put16(0)
	put16(0x010F) // Make, ASCII, at 50
	put16(2)
	put32(11)
	put32(50)
	put16(0x8825) // GPS IFD, at 62
	put16(4)
	put32(1)
	put32(62)
	put32(0)
	t.WriteString("PhoneMaker\x00\x00") // to 62
	// GPS IFD at 62: N, and a latitude at 92.
	put16(2)
	put16(1)
	put16(2)
	put32(2)
	t.WriteString("N\x00\x00\x00")
	put16(2)
	put16(5)
	put32(3)
	put32(92)
	put32(0)
	for _, v := range []uint32{51, 1, 30, 1, 1234, 100} { // 51° 30' 12.34"
		put32(v)
	}
	seg := append([]byte("Exif\x00\x00"), t.Bytes()...)
	app1 := []byte{0xFF, 0xE1, 0, 0}
	binary.BigEndian.PutUint16(app1[2:], uint16(len(seg)+2))
	out := append([]byte{}, jpg[:2]...)
	out = append(out, app1...)
	out = append(out, seg...)
	return append(out, jpg[2:]...)
}
