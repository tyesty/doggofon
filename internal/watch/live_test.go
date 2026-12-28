package watch

import (
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/tyesty/doggofon/internal/sound"
	"github.com/tyesty/doggofon/internal/store"
)

// TestOwnStatesWhileTheDogIsAlone plays two hours, second by second, from the sound to the message.
func TestOwnStatesWhileTheDogIsAlone(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "doggofon.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	h := NewHub(t.Context(), db, nil, "", t.TempDir(), nil)
	if _, err := h.SetStates(States{Own: []State{
		{Name: "Stressed", When: []string{"howl"}, Times: 3, Minutes: 10},
		{Name: "Relaxed", When: []string{MoodResting}, Minutes: 20, Calm: true},
	}}); err != nil {
		t.Fatal(err)
	}
	// Only the own states send messages.
	for _, r := range [][2]string{{"howl", ReactCount}, {MoodMoving, ReactCount}, {MoodResting, ReactOff}, {MoodAsleep, ReactOff}, {"state-1", ReactNotify}, {"state-2", ReactNotify}} {
		if err := h.SetRule(r[0], r[1]); err != nil {
			t.Fatal(r, err)
		}
	}
	s, err := db.StartSession(t0, 0)
	if err != nil {
		t.Fatal(err)
	}
	h.session, h.started = &s, true
	c := &watched{Camera: store.Camera{ID: "a", Name: "A"}, tracker: NewTracker(h.tuning), stored: map[*Episode]*store.Event{}, reacted: map[*Episode]bool{}}
	c.tracker.OnOpen = func(e *Episode) { h.opened(c, e) }
	c.tracker.OnName = func(e *Episode) { h.react(c, e) }
	c.tracker.OnClose = func(e *Episode) { h.closed(c, e) }
	h.cameras["a"] = c
	h.order = []string{"a"}
	c.tracker.Restart(t0)

	second := 0
	var told, moods []string
	h.Notify = func(n Notice) { told = append(told, fmt.Sprintf("%s %d", n.Name, second/60)) }
	last := ""
	howls := []int{5 * 60, 7 * 60, 9 * 60, 60 * 60, 62 * 60, 64 * 60}
	for second = 1; second <= 2*3600; second++ {
		now := t0.Add(time.Duration(second) * time.Second)
		r := sound.Result{Level: -60}
		if slices.ContainsFunc(howls, func(at int) bool { return second >= at && second < at+3 }) {
			r = sound.Result{Level: -20, Heard: "howl"}
		}
		c.tracker.Motion(now, 0)
		c.tracker.Sound(now, r)
		c.tracker.Tick(now)
		h.follow(now)
		if m := h.Mood(); m.Kind != last {
			last = m.Kind
			name := m.Name
			if name == "" {
				name = m.Kind
			}
			moods = append(moods, fmt.Sprintf("%s %d", name, second/60))
		}
	}
	t.Log(moods)
	if want := []string{"Stressed 9", "Relaxed 29", "Stressed 64", "Relaxed 84"}; !slices.Equal(told, want) {
		t.Errorf("told %q, want %q", told, want)
	}
}

func TestAStateIsToldAgainWhenItComesBack(t *testing.T) {
	var n news
	all := func(string) bool { return true }
	mine := func(since float64) Mood { return Mood{Kind: "state-1", Since: at(since), Name: "Mine"} }
	for _, c := range []struct {
		since, now float64
		want       bool
	}{
		{0, 0, true}, {0, 60, false}, {0, 1800, false}, // it goes on
		{2000, 2000, true},
		{2100, 2100, false}, {2100, 2700, true}, // too soon, but it lasted
	} {
		if got := n.check(mine(c.since), at(c.now), all) != ""; got != c.want {
			t.Errorf("since %v at %v: %v", c.since, c.now, got)
		}
	}
}
