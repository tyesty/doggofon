package watch

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/tyesty/doggofon/internal/motion"
	"github.com/tyesty/doggofon/internal/sound"
	"github.com/tyesty/doggofon/internal/store"
	"github.com/tyesty/doggofon/internal/vision"
)

func TestSomebodyElseMovingIsNotTheDog(t *testing.T) {
	tr := NewTracker(DefaultTuning())
	got := record(tr)
	renamed := 0
	tr.OnName = func(*Episode) { renamed++ }
	always := func(int) bool { return true }
	play(tr, 0, 3, nil, always)
	tr.Seen(at(3), MoverOther, false)
	if tr.open[KindMoving] == nil || tr.open[KindStir] != nil {
		t.Error("one picture is not enough to call it somebody else")
	}
	play(tr, 3, 4, nil, always)
	tr.Seen(at(4), MoverOther, false)
	play(tr, 4, 10, nil, always)
	if s := tr.Status(at(10)); s.Activity != ActivityResting || len(s.Others) != 1 || s.Others[0] != KindStir {
		t.Errorf("%+v", s)
	}
	// Now the dog gets up as well.
	tr.Seen(at(10), MoverDog, true)
	play(tr, 10, 20, nil, always)
	if s := tr.Status(at(20)); s.Activity != ActivityMoving || !s.Dog {
		t.Errorf("%+v", s)
	}
	play(tr, 20, 60, nil, nil)
	stir, moving := find(*got, KindStir), find(*got, KindMoving)
	if len(stir) != 1 || len(moving) != 1 || !moving[0].Dog || renamed != 1 {
		t.Fatalf("%+v %+v %d", stir, moving, renamed)
	}
	if s := strict.Summarize(at(0), at(60), *got); s.Totals[KindMoving].Seconds > 12 || s.Calm < 45 {
		t.Errorf("somebody else counts against the calm: %+v", s)
	}
}

func TestUnclearMovementIsOnlyWrittenDown(t *testing.T) {
	tr := NewTracker(DefaultTuning())
	got := record(tr)
	always := func(int) bool { return true }
	play(tr, 0, 5, nil, always)
	tr.Seen(at(5), MoverUnclear, false)
	if s := tr.Status(at(5)); s.Activity != ActivityResting {
		t.Errorf("%+v", s)
	}
	tr.Seen(at(5), MoverDog, true)
	if s := tr.Status(at(5)); s.Activity != ActivityMoving {
		t.Errorf("recognised later: %+v", s)
	}
	tr.Finish(at(6))
	if m := find(*got, KindMoving); len(m) != 1 {
		t.Errorf("%+v", *got)
	}
}

func TestMover(t *testing.T) {
	heat := make([]uint16, motion.FrameSize)
	for y := 40; y < 50; y++ {
		for x := 20; x < 40; x++ { // left, in the middle of the height
			heat[y*motion.Width+x] = 1
		}
	}
	here, there := []vision.Box{{X0: 0.1, Y0: 0.4, X1: 0.3, Y1: 0.6}}, []vision.Box{{X0: 0.7, Y0: 0.4, X1: 0.9, Y1: 0.6}}
	part := []vision.Box{{X0: 0.1, Y0: 0.4, X1: 0.18, Y1: 0.6}}
	for _, c := range []struct {
		seen         vision.Seen
		moved, still bool
		want         Mover
	}{
		{vision.Seen{Dogs: here}, true, false, MoverDog}, {vision.Seen{Dogs: here, People: here}, true, false, MoverDog},
		{vision.Seen{Dogs: here}, false, true, MoverTurn}, {vision.Seen{Dogs: here, People: there}, false, true, MoverUnclear},
		{vision.Seen{Dogs: part}, false, true, MoverUnclear}, // a hand in front of the soft toy
		{vision.Seen{Dogs: here}, false, false, MoverUnclear}, {vision.Seen{People: here}, false, false, MoverOther},
		{vision.Seen{Dogs: there}, false, true, MoverOther}, {vision.Seen{Dogs: there, People: here}, false, true, MoverOther},
		{vision.Seen{Dogs: there}, false, false, MoverUnclear}, {vision.Seen{People: there}, false, false, MoverUnclear}, {vision.Seen{}, false, false, MoverUnclear},
	} {
		if got := mover(heat, c.seen, c.moved, c.still); got != c.want {
			t.Errorf("%+v: %v", c, got)
		}
	}
	if mover(nil, vision.Seen{Dogs: here}, true, false) != MoverUnclear {
		t.Error("nothing moved")
	}
}

func TestLair(t *testing.T) {
	box := func(x float64) vision.Box { return vision.Box{X0: x, Y0: 0.4, X1: x + 0.2, Y1: 0.6} }
	toy := box(0.7)
	var l lair
	step := func(s int, wantMoved, wantStill bool, dogs ...vision.Box) {
		t.Helper()
		if moved, still := l.look(at(float64(s)), dogs); moved != wantMoved || still != wantStill {
			t.Errorf("second %d: moved %v still %v", s, moved, still)
		}
	}
	step(0, false, false, toy)
	step(1, false, true, toy)
	step(2, false, false, vision.Box{X0: 0.8, Y0: 0.4, X1: 0.9, Y1: 0.5}) // half hidden by a hand
	step(3, false, true, toy)
	step(4, false, false) // not recognised for a while
	step(20, false, true, toy)
	step(21, false, false, toy, box(0.1)) // now the dog comes
	step(22, true, false, toy, box(0.25))
	step(23, true, false, toy, box(0.4))
	step(24, false, true, toy, box(0.41)) // and lies down
	step(25, false, true, toy, box(0.38)) // creeping away adds up
	step(26, false, true, toy, box(0.35))
	step(27, false, false, toy, box(0.32))
	step(28, true, false, toy, box(0.29))
	step(29, true, false, toy, box(0.4)) // back again at once
}

func TestFaintDogSoundsNeedASecondOne(t *testing.T) {
	tr := NewTracker(DefaultTuning())
	got := record(tr)
	hear := func(s, level float64) { tr.Sound(at(s), sound.Result{Heard: "whine", Level: level}) }
	hear(1, -62)
	hear(18, -61)
	if tr.Status(at(18)).Heard != "" {
		t.Error("rustling counts as whining")
	}
	hear(21, -60)
	if tr.Status(at(21)).Heard != "whine" {
		t.Error("quiet whining is not heard")
	}
	tr.Tick(at(50))
	hear(60, -35)
	if tr.Status(at(60)).Heard != "whine" {
		t.Error("a clear sound counts at once")
	}
	tr.Tick(at(90))
	if e := find(*got, "whine"); len(e) != 2 || !e[0].Start.Equal(at(18)) || e[0].Hits != 2 {
		t.Errorf("%+v", e)
	}
}

func TestCues(t *testing.T) {
	var c cues
	for s := 0; s < 600; s += 20 {
		c.add("speech", at(float64(s))) // a radio
	}
	c.add("steps", at(570))
	c.add("doorbell", at(590))
	got := c.before(at(600))
	if len(got) != 2 || got[0] != (store.Cue{Kind: "doorbell", Seconds: 10}) || got[1] != (store.Cue{Kind: "steps", Seconds: 30}) {
		t.Errorf("%v", got)
	}
	if got := c.before(at(700)); len(got) != 0 {
		t.Errorf("too long ago: %v", got)
	}
}

func TestNextStep(t *testing.T) {
	const min = time.Minute
	good := func(d time.Duration) Trial { return Trial{Target: d, Lasted: d, First: -1} }
	for name, c := range map[string]struct {
		trials []Trial
		known  []time.Duration
		next   time.Duration
		reason string
	}{
		"first":        {nil, nil, 2 * min, StepFirst},
		"from history": {nil, []time.Duration{30 * min, 10 * min, 20 * min}, 14 * min, StepFirst},
		"longer":       {[]Trial{good(2 * min)}, nil, 3 * min, StepCalm},
		"by a fifth":   {[]Trial{good(20 * min)}, []time.Duration{28 * min}, 24 * min, StepCalm},
		"easy":         {[]Trial{good(2 * min), good(3 * min), good(4 * min)}, nil, 3 * min, StepEasy},
		"after easy":   {[]Trial{good(2 * min), good(3 * min), good(4 * min), good(3 * min)}, nil, 5 * min, StepCalm},
		"sound":        {[]Trial{good(2 * min), {Target: 3 * min, Lasted: 3 * min, First: 2 * min}}, nil, 90 * time.Second, StepSound},
		"after target": {[]Trial{{Target: 2 * min, Lasted: 5 * min, First: 4 * min}}, nil, 3 * min, StepCalm},
		"early":        {[]Trial{{Target: 2 * min, Lasted: min, First: -1}}, nil, 2 * min, StepEarly},
		"blind":        {[]Trial{{Target: 2 * min, Lasted: 2 * min, First: -1, Unknown: min}}, nil, 2 * min, StepBlind},
		"reached":      {[]Trial{good(60 * min)}, []time.Duration{60 * min}, 60 * min, StepReached},
		"never longer": {nil, []time.Duration{9 * time.Hour}, 30 * min, StepFirst},
	} {
		if s := NextStep(60*min, c.trials, c.known); s.Next != c.next || s.Reason != c.reason {
			t.Errorf("%s: %v %s", name, s.Next, s.Reason)
		}
	}
}

func TestClipsOfLabelledEventsStay(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "doggofon.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	h := NewHub(context.Background(), db, nil, "", t.TempDir(), func(string) string { return "" })
	h.KeepClips = time.Hour
	long := time.Now().Add(-48 * time.Hour)
	s, _ := db.StartSession(long, 0)
	var ids []int64
	for range 2 {
		id, _ := db.AddEvent(store.Event{SessionID: s.ID, Kind: "bark", Start: long, End: long})
		_ = db.SetClip(id)
		_ = os.MkdirAll(h.ClipDir(s.ID), 0o700)
		_ = os.WriteFile(h.ClipPath(s.ID, id), []byte("x"), 0o600)
		ids = append(ids, id)
	}
	_ = db.EndSession(s.ID, long.Add(time.Minute))
	if _, err := db.SetLabels(ids[0], []string{"Postman"}); err != nil {
		t.Fatal(err)
	}
	h.expire()
	for i, want := range []bool{true, false} {
		e, _ := db.Event(ids[i])
		_, err := os.Stat(h.ClipPath(s.ID, ids[i]))
		if e.Clip != want || (err == nil) != want {
			t.Errorf("event %d: clip %v, %v", i, e.Clip, err)
		}
	}
}

func TestSoothing(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "doggofon.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	h := NewHub(context.Background(), db, nil, "", t.TempDir(), func(string) string { return "" })
	h.cameras["a"] = &watched{Camera: store.Camera{ID: "a"}, tracker: NewTracker(DefaultTuning()), speakers: map[chan int64]bool{}}
	id, _ := db.AddVoice("Hello", 2*time.Second)
	if err := h.Play("a", id); err != ErrNoSpeaker {
		t.Errorf("%v", err)
	}
	ch, gone, err := h.Speaker("a")
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Play("", id+1); err != store.ErrNotFound {
		t.Errorf("%v", err)
	}
	if err := h.Play("a", id); err != nil || <-ch != id {
		t.Errorf("%v", err)
	}
	s, _ := db.StartSession(at(0), 0)
	h.session = &s
	bark := func(from, to int) {
		play(h.cameras["a"].tracker, from, to, func(int) string { return "bark" }, nil)
	}
	plays := func(now time.Time) bool {
		h.autoSoothe(now)
		select {
		case <-ch:
			return true
		default:
			return false
		}
	}
	bark(0, 8)
	if plays(at(8)) {
		t.Error("nobody switched it on")
	}
	if err := h.SetSoothe(Soothe{Auto: true, Voice: id}); err != nil {
		t.Fatal(err)
	}
	if !plays(at(8)) {
		t.Error("the dog barks and nothing happens")
	}
	bark(8, 20)
	if plays(at(20)) {
		t.Error("too soon again")
	}
	count := 1
	for i := 1; i < 9; i++ {
		bark(i*200, i*200+8)
		if plays(at(float64(i*200 + 8))) {
			count++
		}
	}
	if count != sootheMost {
		t.Errorf("played %d times", count)
	}
	if list, _ := db.Events(s.ID); len(list) != sootheMost || list[0].Kind != KindVoice {
		t.Errorf("%v", list)
	}
	gone()
	if err := h.Play("a", id); err != ErrNoSpeaker {
		t.Errorf("%v", err)
	}
}
