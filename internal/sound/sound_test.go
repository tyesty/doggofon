package sound

import (
	"math"
	"testing"
)

func tone(level float64) []float32 {
	a := math.Pow(10, level/20) * math.Sqrt2
	s := make([]float32, Window)
	for i := range s {
		s[i] = float32(a * math.Sin(float64(i)*0.3))
	}
	return s
}

func TestBoost(t *testing.T) {
	for _, c := range []struct{ in, out float64 }{{-60, -30}, {-40, -25}, {-90, -60}, {-15, -15}} {
		s := tone(c.in)
		if got := Level(boost(s, Level(s))); math.Abs(got-c.out) > 0.5 {
			t.Errorf("%v dB became %.1f, want %v", c.in, got, c.out)
		}
	}
	silent := make([]float32, Window)
	if got := Level(boost(silent, Level(silent))); got != -100 {
		t.Errorf("silence became %v", got)
	}
}

func TestGroupsMatchTheModelsClasses(t *testing.T) {
	groups, names, err := loadGroups()
	if err != nil || len(names) != 521 || len(groups) == 0 {
		t.Fatalf("%d groups, %d classes, %v", len(groups), len(names), err)
	}
}
