// Package icon draws DriveThru's icon (a drive on a colored tile) in code, so
// the repository needs no image files.
package icon

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
)

// Color is the color of the tile. The tray shows its state with it.
type Color color.NRGBA

var (
	Gray   = Color{0x9c, 0xa3, 0xaf, 0xff} // not connected
	Blue   = Color{0x25, 0x63, 0xeb, 0xff} // connected; also the program's icon
	Green  = Color{0x16, 0xa3, 0x4a, 0xff} // uploading
	Orange = Color{0xf9, 0x73, 0x16, 0xff} // files wait for their upload
	Red    = Color{0xdc, 0x26, 0x26, 0xff} // something is wrong

	white = color.NRGBA{0xff, 0xff, 0xff, 0xff}
	light = color.NRGBA{0x22, 0xc5, 0x5e, 0xff}
)

// draw returns an n x n icon.
func draw(n int, c Color) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, n, n))
	bg, led := color.NRGBA(c), color.NRGBA(c)
	if c == Blue {
		led = light
	}
	r := float64(n) / 5 // corner radius of the tile
	inside := func(x, y, x0, y0, x1, y1, rad float64) bool {
		cx := min(max(x, x0+rad), x1-rad)
		cy := min(max(y, y0+rad), y1-rad)
		return (x-cx)*(x-cx)+(y-cy)*(y-cy) <= rad*rad
	}
	f := float64(n)
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			px, py := float64(x)+0.5, float64(y)+0.5
			switch {
			case !inside(px, py, 0, 0, f, f, r):
			case inside(px, py, f*0.72, f*0.52, f*0.82, f*0.62, f*0.05):
				img.SetNRGBA(x, y, led) // the drive's light
			case inside(px, py, f*0.14, f*0.40, f*0.86, f*0.74, f*0.08):
				img.SetNRGBA(x, y, white) // the drive
			default:
				img.SetNRGBA(x, y, bg)
			}
		}
	}
	return img
}

// PNG returns the icon as PNG data.
func PNG(n int, c Color) []byte {
	var b bytes.Buffer
	png.Encode(&b, draw(n, c))
	return b.Bytes()
}

// ICO returns a Windows .ico holding one PNG image (Windows Vista and later
// read PNG inside ICO).
func ICO(n int, c Color) []byte {
	p := PNG(n, c)
	var b bytes.Buffer
	dim := byte(n)
	if n >= 256 {
		dim = 0 // 0 means 256
	}
	binary.Write(&b, binary.LittleEndian, struct {
		Reserved, Type, Count uint16
		W, H, Colors, Res     byte
		Planes, Bits          uint16
		Size, Offset          uint32
	}{0, 1, 1, dim, dim, 0, 0, 1, 32, uint32(len(p)), 22})
	b.Write(p)
	return b.Bytes()
}

// Image returns the n x n icon as an image.
func Image(n int, c Color) image.Image { return draw(n, c) }
