package motion

import (
	"math"
	"math/rand/v2"
	"testing"
)

func TestShift(t *testing.T) {
	// A wide room of random furniture, of which each frame shows a part.
	const w, h = 3 * Width, 3 * Height
	r := rand.New(rand.NewPCG(1, 2))
	room := make([]byte, w*h)
	for range 400 {
		x, y, v := r.IntN(w), r.IntN(h), byte(30+r.IntN(200))
		for j := y; j < min(h, y+8+r.IntN(50)); j++ {
			for i := x; i < min(w, x+60); i++ {
				room[j*w+i] = v
			}
		}
	}
	view := func(x, y int, lighter byte) []byte {
		f := make([]byte, FrameSize)
		for j := range Height {
			for i := range Width {
				f[j*Width+i] = room[(Height+y+j)*w+Width+x+i]/2 + lighter
			}
		}
		return f
	}
	for _, c := range [][2]int{{0, 0}, {15, 0}, {-60, 10}, {0, 40}, {50, -10}, {80, 0}, {-75, 5}} {
		after := view(c[0], c[1], 20)
		for j := 30; j < 70; j++ { // somebody walks through
			for i := 40; i < 65; i++ {
				after[j*Width+i] = 200
			}
		}
		x, y, ok := Shift(view(0, 0, 0), after)
		if !ok || math.Abs(x*Width-float64(c[0])) > 1 || math.Abs(y*Height-float64(c[1])) > 1 {
			t.Errorf("%v: %v %v %v", c, x*Width, y*Height, ok)
		}
	}
	noise := make([]byte, FrameSize)
	for i := range noise {
		noise[i] = byte(r.IntN(256))
	}
	if _, _, ok := Shift(view(0, 0, 0), noise); ok {
		t.Error("sure about another picture")
	}
}
