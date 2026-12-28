package watch

import (
	"slices"
	"testing"

	"github.com/tyesty/doggofon/internal/store"
)

func ev(id int64, camera, kind string, from, to float64, hits int, peak float64, clip bool) store.Event {
	return store.Event{ID: id, SessionID: 1, CameraID: camera, Kind: kind, Start: at(from), End: at(to), Hits: hits, Peak: peak, Clip: clip}
}

func TestOneBarkOnThreeCamerasIsOneBout(t *testing.T) {
	list := []store.Event{
		ev(1, "ipad", "bark", 20.9, 22.8, 5, -31, true),
		ev(2, "mini", "bark", 21.1, 22.7, 4, -23, true),
		ev(3, "phone", "bark", 21.2, 22.7, 4, -14, true),
		ev(4, "mini", KindMoving, 21, 30, 9, 0.1, true),
		ev(5, "ipad", KindMoving, 22, 30, 9, 0.1, true),
		ev(6, "mini", "howl", 36, 37, 2, -50, false), // too long after the bark
	}
	list[1].Labels = []string{"Door"}
	b := Bouts(list)
	if len(b) != 4 {
		t.Fatalf("%d bouts: %+v", len(b), b)
	}
	// Something moves on two cameras, the mini heard it louder.
	if b[0].ID != 2 || b[0].CameraID != "mini" || !b[0].Start.Equal(at(20.9)) || !b[0].End.Equal(at(22.8)) || len(b[0].Views) != 3 || !slices.Equal(b[0].Labels, []string{"Door"}) {
		t.Errorf("%+v", b[0])
	}
	best := func(what string, id int64) {
		t.Helper()
		for _, b := range Bouts(list) {
			if len(b.Views) == 3 && b.ID != id {
				t.Errorf("%s: best is %d", what, b.ID)
			}
		}
	}
	// The camera on which the dog moves is better than the one that hears it loudest.
	list[4].Dog = true
	best("moving", 1)
	// Nothing at that time: it is where something moved last, even if nobody knows what it was.
	list = append([]store.Event{ev(7, "mini", KindMoving, 0, 3, 5, 0.1, true), ev(8, "ipad", KindMoving, 5, 8, 5, 0.1, true)}, list[:3]...)
	list[0].Dog = true
	best("moved last", 1)
	list[1].Kind = KindStir
	best("somebody else", 2)
	// What a camera really saw counts more than that.
	list[2].Seen, list[3].Seen = 3, 1
	best("seen", 1)
	// But a picture has to be there.
	list[2].Clip = false
	best("no picture", 2)
}

func TestSeenNeedsNoMovement(t *testing.T) {
	tr := NewTracker(DefaultTuning())
	tr.Seen(at(0), MoverUnclear, true)
	tr.hit(at(2), "bark", -20)
	tr.Seen(at(3), MoverUnclear, true)
	tr.Seen(at(5), MoverUnclear, false)
	if e := tr.open["bark"]; e.Seen != 2 || e.Dog {
		t.Errorf("%+v", e)
	}
	tr.hit(at(20), "howl", -20)
	if e := tr.open["howl"]; e.Seen != 0 {
		t.Errorf("%+v", e)
	}
}

func TestABoutNamesWhatCountsInIt(t *testing.T) {
	b := Bouts([]store.Event{
		ev(1, "a", "bark", 0, 78, 60, -10, true),
		ev(2, "b", "howl", 1, 29, 20, -20, true),
		ev(3, "a", "whine", 25, 25, 1, -40, true),
		ev(4, "b", "howl", 88, 90, 5, -20, true), // goes on after a short pause
		ev(5, "a", "cough", 10, 11, 2, -30, false),
	})
	if len(b) != 2 || !slices.Equal(b[0].Kinds, []string{"bark", "howl"}) || !b[0].End.Equal(at(90)) || b[0].Views[1].ID != 2 || len(b[0].Views) != 2 {
		t.Fatalf("%+v", b)
	}
}

func TestSessionsStayApart(t *testing.T) {
	a, b := ev(1, "a", "bark", 0, 1, 1, -10, false), ev(2, "b", "bark", 0, 1, 1, -10, false)
	b.SessionID = 2
	if got := Bouts([]store.Event{b, a}); len(got) != 2 || got[0].ID != 1 {
		t.Errorf("%+v", got)
	}
}

func TestTheSummaryCountsBouts(t *testing.T) {
	s := strict.Summarize(t0, at(1000), []Episode{
		{Kind: "bark", Start: at(100), End: at(101)}, {Kind: "howl", Start: at(105), End: at(110)}, {Kind: "bark", Start: at(140), End: at(141)},
	})
	if s.Sounds != (Total{Seconds: 7, Episodes: 2}) || s.Totals["bark"].Episodes != 2 {
		t.Errorf("%+v %+v", s.Sounds, s.Totals)
	}
}

func TestSettle(t *testing.T) {
	const min = 60
	bark := func(m float64) Episode { return Episode{Kind: "bark", Start: at(m * min), End: at(m*min + 5)} }
	moves := func(m, secs float64) Episode {
		return Episode{Kind: KindMoving, Start: at(m * min), End: at(m*min + secs)}
	}
	for name, c := range map[string]struct {
		end      float64
		episodes []Episode
		settled  int
		restless bool
	}{
		"calm from the start":         {20, nil, 0, false},
		"too short to tell":           {14, nil, -1, false},
		"after the last early bark":   {120, []Episode{bark(1), bark(10), bark(22), bark(36), bark(110)}, 36*min + 5, false},
		"turning over is still rest":  {60, []Episode{bark(5), moves(12, 6)}, 5*min + 5, false},
		"walking around is not":       {60, []Episode{bark(5), moves(12, 30)}, 12*min + 30, false},
		"never":                       {60, []Episode{bark(5), bark(18), bark(30), bark(44), bark(50)}, -1, true},
		"somebody else hardly counts": {60, []Episode{bark(5), {Kind: KindStir, Start: at(8 * min), End: at(9 * min)}}, 5*min + 5, false},
		"nobody knows":                {60, []Episode{{Kind: KindNoSound, Start: at(5 * min), End: at(55 * min)}}, -1, false},
	} {
		s := strict.Summarize(t0, at(c.end*min), c.episodes)
		if s.Settled != c.settled || s.Restless != c.restless {
			t.Errorf("%s: %d %v", name, s.Settled, s.Restless)
		}
	}
}

func TestFocus(t *testing.T) {
	var f focus
	level := map[string]int{}
	order := []string{"a", "b", "c"}
	step := func(from, to int, want string) {
		t.Helper()
		for s := from; s < to; s++ {
			f.choose(at(float64(s)), order, func(id string) int { return level[id] })
		}
		if f.camera != want {
			t.Errorf("at %d: %q instead of %q", to, f.camera, want)
		}
	}
	step(0, 2, "")
	level["b"] = 1
	step(2, 3, "b") // the first picture at once
	level["a"], level["c"] = 1, 1
	step(3, 20, "b") // equals change nothing
	level["c"] = 5
	step(20, 21, "b") // could be a flicker
	step(21, 22, "c")
	level["a"], level["c"] = 5, 4
	step(22, 27, "c") // not too often
	step(27, 29, "a")
	level["a"] = 0
	step(29, 30, "c") // no picture, no waiting
}

func TestInterest(t *testing.T) {
	tr := NewTracker(DefaultTuning())
	if tr.interest(t0) != 0 {
		t.Error("no picture")
	}
	play(tr, 0, 10, nil, nil)
	if n := tr.interest(at(10)); n != 1 {
		t.Error(n)
	}
	play(tr, 10, 14, nil, func(int) bool { return true })
	if n := tr.interest(at(14)); n != 3 {
		t.Error(n)
	}
	tr.Seen(at(14), MoverDog, true)
	if n := tr.interest(at(14)); n != 5 {
		t.Error(n)
	}
	play(tr, 14, 35, nil, nil)
	if n := tr.interest(at(35)); n != 4 {
		t.Error(n)
	}
	play(tr, 35, 50, nil, nil)
	if n := tr.interest(at(50)); n != 2 {
		t.Error(n)
	}

	// Somebody else walks around on a camera without the dog.
	tr = NewTracker(DefaultTuning())
	play(tr, 0, 4, nil, func(int) bool { return true })
	for range strangeEnough {
		tr.Seen(at(4), MoverOther, false)
	}
	if n := tr.interest(at(4)); n != 2 {
		t.Error(n)
	}
}
