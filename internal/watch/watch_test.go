package watch

import (
	"testing"
	"time"

	"github.com/tyesty/doggofon/internal/sound"
)

var t0 = time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)

func at(s float64) time.Time { return t0.Add(time.Duration(s * float64(time.Second))) }

// play feeds a camera for the given seconds; heard and moving decide per second.
func play(tr *Tracker, from, to int, heard func(int) string, moving func(int) bool) {
	for s := from; s < to; s++ {
		for q := range 4 {
			share := 0.0
			if moving != nil && moving(s) {
				share = 0.05
			}
			tr.Motion(at(float64(s)+float64(q)/4), share)
		}
		h := ""
		if heard != nil {
			h = heard(s)
		}
		tr.Sound(at(float64(s)+0.9), sound.Result{Heard: h, Level: -40})
	}
}

func record(tr *Tracker) *[]Episode {
	var closed []Episode
	tr.OnClose = func(e *Episode) { closed = append(closed, *e) }
	return &closed
}

func find(list []Episode, kind string) []Episode {
	var out []Episode
	for _, e := range list {
		if e.Kind == kind {
			out = append(out, e)
		}
	}
	return out
}

func TestBarksCloseTogetherAreOneEpisode(t *testing.T) {
	tr := NewTracker(DefaultTuning())
	got := record(tr)
	play(tr, 0, 90, func(s int) string {
		if s == 10 || s == 15 || s == 20 || s == 60 {
			return "bark"
		}
		return ""
	}, nil)
	barks := find(*got, "bark")
	if len(barks) != 2 || barks[0].Hits != 3 || barks[1].Hits != 1 {
		t.Fatalf("got %+v", barks)
	}
}

func TestTwitchIsNotMoving(t *testing.T) {
	tr := NewTracker(DefaultTuning())
	for i := range 80 {
		share := 0.0
		if i%10 == 0 {
			share = 0.05
		}
		tr.Motion(at(float64(i)/4), share)
	}
	if s := tr.Status(at(20)); s.Activity != ActivityResting {
		t.Fatalf("twitch made it %s", s.Activity)
	}
}

func TestMovingThenResting(t *testing.T) {
	tr := NewTracker(DefaultTuning())
	got := record(tr)
	play(tr, 0, 60, nil, func(s int) bool { return s >= 10 && s < 25 })
	m := find(*got, KindMoving)
	if len(m) != 1 || m[0].End.Sub(m[0].Start) < 12*time.Second {
		t.Fatalf("got %+v", m)
	}
}

func TestLostStreamIsNeverResting(t *testing.T) {
	tr := NewTracker(DefaultTuning())
	if tr.Status(t0).Activity != ActivityUnknown {
		t.Fatal("no signal yet must be unknown")
	}
	play(tr, 0, 20, nil, nil)
	for s := 20; s < 60; s++ {
		tr.Tick(at(float64(s)))
	}
	s := tr.Status(at(60))
	if s.Activity != ActivityUnknown || s.Picture || s.Sound {
		t.Fatalf("got %+v", s)
	}
	if len(tr.Open()) != 2 {
		t.Fatalf("expected two gaps, got %d", len(tr.Open()))
	}
}

func TestMutedMicrophoneIsAGap(t *testing.T) {
	tr := NewTracker(DefaultTuning())
	for s := range 60 {
		tr.Motion(at(float64(s)), 0)
		tr.Sound(at(float64(s)), sound.Result{Level: -100})
	}
	if st := tr.Status(at(60)); st.Sound || !st.Picture {
		t.Fatalf("got %+v", st)
	}
}

func TestSummary(t *testing.T) {
	s := strict.Summarize(t0, at(1000), []Episode{
		{Kind: "bark", Start: at(100), End: at(120)},
		{Kind: "bark", Start: at(110), End: at(130)}, // second camera, same barking
		{Kind: KindMoving, Start: at(120), End: at(200)},
		{Kind: KindNoPicture, Start: at(900), End: at(1000)},
	})
	if s.Totals["bark"] != (Total{Seconds: 30, Episodes: 1}) {
		t.Errorf("bark %+v", s.Totals["bark"])
	}
	if s.Calm != 800 || s.LongestCalm != 700 || s.Unknown != 100 || s.FirstSound != 100 {
		t.Errorf("got %+v", s)
	}
}

func TestSummaryWithoutSignalIsNotCalm(t *testing.T) {
	s := strict.Summarize(t0, at(600), []Episode{{Kind: KindNoPicture, Start: t0, End: at(600)}})
	if s.Calm != 0 || s.Unknown != 600 {
		t.Fatalf("got %+v", s)
	}
}

func TestVagueSoundsJoinTheNamedEpisode(t *testing.T) {
	tr := NewTracker(DefaultTuning())
	got := record(tr)
	for s := range 40 {
		r := sound.Result{Level: -40}
		switch s {
		case 5, 8:
			r.Heard, r.Vague = "dog", true
		case 6:
			r.Heard = "bark"
		}
		tr.Sound(at(float64(s)), r)
	}
	if len(find(*got, "dog")) != 0 || len(find(*got, "bark")) != 1 || find(*got, "bark")[0].Hits != 3 {
		t.Fatalf("got %+v", *got)
	}
}
