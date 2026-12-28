package watch

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tyesty/doggofon/internal/store"
)

func TestTurningOverDoesNotWakeTheDog(t *testing.T) {
	tr := NewTracker(DefaultTuning())
	got := record(tr)
	always := func(int) bool { return true }
	mood := Mood{Kind: MoodAsleep, Since: at(-1000)}
	look := func(s float64) {
		tr.Tick(at(s))
		st := tr.Status(at(s))
		st.Sound = true
		mood = mood.follow(moodOf([]moodInput{{Status: st}}), at(s))
	}
	play(tr, 0, 1, nil, always)
	look(1)
	for s := 1.0; s < 5; s++ {
		tr.Seen(at(s), MoverTurn, true)
		play(tr, int(s), int(s)+1, nil, always)
		look(s + 1)
	}
	if mood.Kind != MoodAsleep || !mood.Since.Equal(at(-1000)) {
		t.Errorf("%+v", mood)
	}
	// Then it gets up.
	tr.Seen(at(5), MoverDog, true)
	play(tr, 5, 9, nil, always)
	look(9)
	if mood.Kind != MoodMoving {
		t.Errorf("%+v", mood)
	}
	play(tr, 9, 60, nil, nil)
	turn, moving := find(*got, KindTurn), find(*got, KindMoving)
	if len(turn) != 1 || len(moving) != 1 || !moving[0].Dog {
		t.Fatalf("%+v %+v", turn, moving)
	}
	if s := strict.Summarize(at(0), at(60), *got); s.Totals[KindTurn].Episodes != 1 || s.Calm < 40 {
		t.Errorf("%+v", s)
	}
}

func TestMostlyUnclearIsNotTurningOver(t *testing.T) {
	tr := NewTracker(DefaultTuning())
	always := func(int) bool { return true }
	for s := range 6 {
		play(tr, s, s+1, nil, always)
		tr.Seen(at(float64(s+1)), MoverUnclear, false)
	}
	tr.Seen(at(6), MoverTurn, true)
	if tr.open[KindMoving] == nil || tr.open[KindTurn] != nil {
		t.Errorf("%+v", tr.open)
	}
}

// When the dog howls, all cameras hear it. Their clips must not be cut at the same time.
func TestClipsAreCutOneAfterTheOther(t *testing.T) {
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "doggofon.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	// Stands in for ffmpeg: notes when it begins and ends, and writes the clip.
	log, tool := filepath.Join(dir, "log"), filepath.Join(dir, "ffmpeg")
	script := "#!/bin/sh\necho + >>" + log + "\nsleep 0.1\necho - >>" + log + "\nfor f; do :; done\necho x >\"$f\"\n"
	if err := os.WriteFile(tool, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	h := NewHub(context.Background(), db, nil, tool, dir, func(string) string { return "" })
	s, err := db.StartSession(time.Now(), 0)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now().Add(-time.Minute)
	for i := range 6 {
		c := &watched{Camera: store.Camera{ID: "cam" + strconv.Itoa(i)}, stored: map[*Episode]*store.Event{}}
		if err := os.MkdirAll(h.segments(c.ID), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(h.segments(c.ID), strconv.FormatInt(start.Unix(), 10)+".ts"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		ev := store.Event{SessionID: s.ID, CameraID: c.ID, Kind: "howl", Start: start, End: start}
		if ev.ID, err = db.AddEvent(ev); err != nil {
			t.Fatal(err)
		}
		ev.Seen = 1 // all of them show the dog
		if err := db.UpdateEvent(ev); err != nil {
			t.Fatal(err)
		}
		h.work.Add(1)
		go h.clip(c, &Episode{Kind: "howl", Start: start, End: start}, ev)
	}
	h.Wait()
	raw, _ := os.ReadFile(log)
	if got := strings.ReplaceAll(string(raw), "\n", ""); got != strings.Repeat("+-", 6) {
		t.Error(got)
	}
	events, err := db.Events(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range events {
		if !e.Clip {
			t.Errorf("event %d has no clip", e.ID)
		}
	}
}
