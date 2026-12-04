package meta

import (
	"encoding/binary"
	"errors"
	"testing"
)

// A WebP of a few bytes that declares a 16384 × 16384 canvas is refused
// before it is decoded, so one photo cannot make the API allocate gigabytes.
func TestWebPToJPEG_RefusesAHugeCanvas(t *testing.T) {
	t.Parallel()
	const side = 16384
	header := uint32(side-1) | uint32(side-1)<<14 | 1<<28 // width-1, height-1, alpha, version 0
	chunk := make([]byte, 5)
	chunk[0] = 0x2f // the VP8L signature
	binary.LittleEndian.PutUint32(chunk[1:], header)
	body := append([]byte("WEBPVP8L"), 0, 0, 0, 0)
	binary.LittleEndian.PutUint32(body[8:], uint32(len(chunk)))
	body = append(body, chunk...)
	data := append([]byte("RIFF"), 0, 0, 0, 0)
	binary.LittleEndian.PutUint32(data[4:], uint32(len(body)))
	data = append(data, body...)
	if _, err := webpToJPEG(data); !errors.Is(err, ErrBadImage) {
		t.Fatalf("a 16384 × 16384 WebP: %v, want ErrBadImage", err)
	}
}
