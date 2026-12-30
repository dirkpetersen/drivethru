package icon

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"math"
)

// drawBucket returns an n x n picture of a bucket, the icon of the folders
// that are S3 buckets.
func drawBucket(n int) *image.NRGBA {
	const fine = 8 // samples per pixel and direction, for smooth edges
	var (
		front  = [3]float64{0x3f, 0xa0, 0x37}
		shade  = [3]float64{0x2b, 0x7a, 0x27}
		rim    = [3]float64{0x8f, 0xd1, 0x7f}
		inside = [3]float64{0x1b, 0x55, 0x1a}
		metal  = [3]float64{0x6b, 0x72, 0x80}
	)
	const (
		topY, topRX, topRY = 0.34, 0.40, 0.115 // the opening
		lowY, lowRX, lowRY = 0.86, 0.28, 0.075 // the bottom
	)
	// small pictures need a stronger rim and handle
	line := max(0.035, 0.9/float64(n))
	ellipse := func(x, y, cy, rx, ry float64) float64 {
		return (x-0.5)*(x-0.5)/(rx*rx) + (y-cy)*(y-cy)/(ry*ry)
	}
	at := func(x, y float64) (c [3]float64, ok bool) {
		switch {
		case ellipse(x, y, topY, topRX-line, topRY-line*0.8) <= 1:
			return inside, true
		case ellipse(x, y, topY, topRX, topRY) <= 1:
			return rim, true
		}
		if y >= topY && y <= lowY+lowRY {
			part := min((y-topY)/(lowY-topY), 1)
			half := topRX + (lowRX-topRX)*part
			if math.Abs(x-0.5) <= half && (y <= lowY || ellipse(x, y, lowY, lowRX, lowRY) <= 1) {
				k := min(max((x-0.5)/half*0.5+0.5, 0), 1) // darker to the right
				for i := range c {
					c[i] = front[i] + (shade[i]-front[i])*k
				}
				return c, true
			}
		}
		// the handle: half an ellipse above the opening
		if y < topY {
			const rx, ry = topRX - 0.02, 0.27
			if ellipse(x, y, topY, rx, ry) <= 1 && ellipse(x, y, topY, rx-line, ry-line) > 1 {
				return metal, true
			}
		}
		return c, false
	}
	img := image.NewNRGBA(image.Rect(0, 0, n, n))
	for py := range n {
		for px := range n {
			var sum [3]float64
			hits := 0
			for sy := range fine {
				for sx := range fine {
					x := (float64(px) + (float64(sx)+0.5)/fine) / float64(n)
					y := (float64(py) + (float64(sy)+0.5)/fine) / float64(n)
					if c, ok := at(x, y); ok {
						hits++
						for i := range sum {
							sum[i] += c[i]
						}
					}
				}
			}
			if hits > 0 {
				h := float64(hits)
				img.SetNRGBA(px, py, color.NRGBA{uint8(sum[0] / h), uint8(sum[1] / h), uint8(sum[2] / h), uint8(255 * hits / (fine * fine))})
			}
		}
	}
	return img
}

// BucketICO returns the bucket as a Windows .ico in the sizes Explorer uses.
func BucketICO() []byte {
	sizes := []int{16, 20, 24, 32, 48, 64, 96, 256}
	var head, body bytes.Buffer
	binary.Write(&head, binary.LittleEndian, [3]uint16{0, 1, uint16(len(sizes))})
	for _, n := range sizes {
		var p bytes.Buffer
		png.Encode(&p, drawBucket(n))
		binary.Write(&head, binary.LittleEndian, struct {
			W, H, Colors, Res byte
			Planes, Bits      uint16
			Size, Offset      uint32
		}{byte(n), byte(n), 0, 0, 1, 32, uint32(p.Len()), uint32(6 + 16*len(sizes) + body.Len())}) // 256 becomes 0, as it must
		body.Write(p.Bytes())
	}
	return append(head.Bytes(), body.Bytes()...)
}
