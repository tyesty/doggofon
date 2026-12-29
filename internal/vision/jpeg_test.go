package vision

import (
	"bytes"
	"image/jpeg"
	"testing"
)

func TestJPEG(t *testing.T) {
	const bar = 91 // what a wide picture leaves free above and below
	frame := bytes.Repeat([]byte{0x72}, FrameSize)
	for i := bar * Size; i < (Size-bar)*Size; i++ {
		copy(frame[i*3:], []byte{20, 40, 220}) // blue, green, red
	}
	raw, err := JPEG(frame)
	if err != nil {
		t.Fatal(err)
	}
	img, err := jpeg.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if s := img.Bounds().Size(); s.X != Size || s.Y != Size-2*bar {
		t.Errorf("with padding: %v", s)
	}
	if r, _, b, _ := img.At(200, 100).RGBA(); r>>8 < 200 || b>>8 > 50 {
		t.Errorf("wrong colours: red %d, blue %d", r>>8, b>>8)
	}
	if _, err := JPEG(bytes.Repeat([]byte{0x72}, FrameSize)); err != nil {
		t.Error("a grey picture:", err)
	}
}
