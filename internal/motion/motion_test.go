package motion

import "testing"

func frame(base byte, x, w int) []byte {
	f := make([]byte, FrameSize)
	for i := range f {
		f[i] = base
		if c := i % Width; c >= x && c < x+w {
			f[i] = base + 80
		}
	}
	return f
}

func TestStillPictureHasNoMotion(t *testing.T) {
	var d Detector
	for range 10 {
		if m := d.Add(frame(50, 10, 8)); m != 0 {
			t.Fatalf("still picture gave %v", m)
		}
	}
}

func TestMovingBlockIsMotion(t *testing.T) {
	var d Detector
	var last float64
	for i := range 6 {
		last = d.Add(frame(50, 10+i*8, 8))
	}
	if last < 0.05 {
		t.Fatalf("moving block gave %v", last)
	}
}

func TestLightSwitchIsNotMotion(t *testing.T) {
	var d Detector
	for i := range 12 {
		base := byte(30)
		if i >= 5 {
			base = 130
		}
		if m := d.Add(frame(base, 10, 8)); m != 0 {
			t.Fatalf("frame %d: light switch gave %v", i, m)
		}
	}
}
