package asaasfake

import (
	"bytes"
	"encoding/base64"
	"hash/fnv"
	"image"
	"image/color"
	"image/png"
)

// qrPNGBase64 draws a small black and white grid, derived from text, as a
// base64 PNG. It is not a scannable QR code: the dev stack shows the
// "copia e cola" text, which is what matters, and a real image so the page
// is laid out as it will be.
func qrPNGBase64(text string) string {
	const modules, scale = 25, 6
	img := image.NewGray(image.Rect(0, 0, modules*scale, modules*scale))
	for i := range img.Pix {
		img.Pix[i] = 0xff
	}
	h := fnv.New64a()
	_, _ = h.Write([]byte(text)) // a hash write never fails
	state := h.Sum64() | 1
	for my := 0; my < modules; my++ {
		for mx := 0; mx < modules; mx++ {
			state ^= state << 13
			state ^= state >> 7
			state ^= state << 17
			if finder(mx, my, modules) || (!inFinderZone(mx, my, modules) && state&1 == 1) {
				fill(img, mx, my, scale)
			}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return ""
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

func fill(img *image.Gray, mx, my, scale int) {
	for y := my * scale; y < (my+1)*scale; y++ {
		for x := mx * scale; x < (mx+1)*scale; x++ {
			img.SetGray(x, y, color.Gray{Y: 0})
		}
	}
}

func inFinderZone(x, y, n int) bool {
	near := func(v int) bool { return v < 8 }
	far := func(v int) bool { return v >= n-8 }
	return (near(x) && near(y)) || (far(x) && near(y)) || (near(x) && far(y))
}

// finder draws the three square markers of a QR code.
func finder(x, y, n int) bool {
	for _, o := range [][2]int{{0, 0}, {n - 7, 0}, {0, n - 7}} {
		dx, dy := x-o[0], y-o[1]
		if dx < 0 || dy < 0 || dx > 6 || dy > 6 {
			continue
		}
		edge := dx == 0 || dy == 0 || dx == 6 || dy == 6
		core := dx >= 2 && dx <= 4 && dy >= 2 && dy <= 4
		return edge || core
	}
	return false
}
