package watch

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/tyesty/doggofon/internal/sound"
	"github.com/tyesty/doggofon/internal/store"
)

func good(activity string) moodInput {
	return moodInput{Status: Status{Picture: true, Sound: true, Activity: activity}, Counts: true}
}

func TestMoodIsNeverCalmWithoutSignal(t *testing.T) {
	blind := moodInput{Status: Status{Sound: true, Activity: ActivityUnknown}, Counts: true}
	never := moodInput{Status: Status{Activity: ActivityUnknown}}
	barks := good(ActivityMoving)
	barks.Heard, barks.At = "bark", t0
	for name, c := range map[string]struct {
		in   []moodInput
		want string
	}{
		"no camera":            {nil, MoodUnknown},
		"calm":                 {[]moodInput{good(ActivityResting)}, MoodResting},
		"one went blind":       {[]moodInput{good(ActivityResting), blind}, MoodUnknown},
		"one was never on":     {[]moodInput{good(ActivityResting), never}, MoodResting},
		"only one never on":    {[]moodInput{never}, MoodUnknown},
		"moves beside a gap":   {[]moodInput{good(ActivityMoving), blind}, MoodMoving},
		"barks while moving":   {[]moodInput{barks, blind}, "bark"},
		"sound but no picture": {[]moodInput{blind}, MoodUnknown},
	} {
		if got := moodOf(c.in); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
}

// tell plays kinds second by second and returns the messages with their time.
func tell(kinds func(s int) string, seconds int, wants func(string) bool) map[int]string {
	var m Mood
	var n news
	out := map[int]string{}
	for s := range seconds {
		now := at(float64(s))
		m = m.follow(kinds(s), now)
		if k := n.check(m, now, wants); k != "" {
			out[s] = k
		}
	}
	return out
}

func all(string) bool { return true }

func TestMessagesAboutTheMood(t *testing.T) {
	got := tell(func(s int) string {
		if s >= 100 && s < 160 || s >= 300 && s < 330 {
			return MoodMoving
		}
		return MoodResting
	}, 1400, all)
	// Calm from the start is no news; the second walk comes too soon after the first.
	want := map[int]string{105: MoodMoving, 220: MoodResting, 330 + 900: MoodAsleep}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for s, k := range want {
		if got[s] != k {
			t.Errorf("got %v, want %v", got, want)
		}
	}
	if got := tell(func(int) string { return MoodMoving }, 60, func(string) bool { return false }); len(got) != 0 {
		t.Errorf("unwanted: %v", got)
	}
	if got := tell(func(s int) string {
		if s%4 == 0 {
			return MoodMoving
		}
		return MoodResting
	}, 1200, all); len(got) != 0 {
		t.Errorf("short stirring: %v", got)
	}
}

func TestOtherSoundsAreNotTheDogs(t *testing.T) {
	tr := NewTracker(DefaultTuning())
	got := record(tr)
	for s := range 40 {
		tr.Motion(at(float64(s)), 0)
		r := sound.Result{Level: -40}
		if s == 10 || s == 12 {
			r.Others = []string{"cough"}
		}
		if s == 11 {
			r.Heard = "bark"
		}
		tr.Sound(at(float64(s)+0.5), r)
		if s == 12 {
			if v := tr.Status(at(12.6)); v.Heard != "bark" || len(v.Others) != 1 || v.Others[0] != "cough" {
				t.Errorf("status %+v", v)
			}
		}
	}
	if len(find(*got, "cough")) != 1 || len(find(*got, "bark")) != 1 {
		t.Fatalf("got %+v", *got)
	}
	s := strict.Summarize(at(0), at(40), []Episode{{Kind: "cough", Start: at(10), End: at(20)}})
	if s.Calm != 40 || s.Sounds.Episodes != 0 || s.FirstSound != -1 || s.Totals["cough"].Episodes != 1 {
		t.Errorf("a cough counts against the dog: %+v", s)
	}
}

func TestRulesAreKeptAndChecked(t *testing.T) {
	path := filepath.Join(t.TempDir(), "doggofon.db")
	open := func() *Hub {
		db, err := store.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		h := NewHub(t.Context(), db, nil, "", t.TempDir(), nil)
		if err := h.loadRules(); err != nil {
			t.Fatal(err)
		}
		return h
	}
	h := open()
	if h.reaction("cough") != ReactOff || h.reaction("bark") != ReactNotify {
		t.Error("defaults")
	}
	if err := h.SetRule("cough", ReactNotify); err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][2]string{{"bark", ReactOff}, {"cough", "x"}, {"nothing", ReactCount}, {MoodResting, ReactRecord}} {
		if h.SetRule(bad[0], bad[1]) != ErrReaction {
			t.Errorf("%v was accepted", bad)
		}
	}
	if open().reaction("cough") != ReactNotify {
		t.Error("the choice was lost")
	}
}

func TestClipSpanIsKeptAndChecked(t *testing.T) {
	path := filepath.Join(t.TempDir(), "doggofon.db")
	open := func() *Hub {
		db, err := store.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		return NewHub(t.Context(), db, nil, "", t.TempDir(), nil)
	}
	h := open()
	if h.ClipSpan() != defaultClipSpan {
		t.Error("default")
	}
	if err := h.SetClipSpan(ClipSpan{Before: 0, After: 10}); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []ClipSpan{{-1, 2}, {3, ClipSpanMax + 1}} {
		if h.SetClipSpan(bad) != ErrClipSpan {
			t.Errorf("%+v was accepted", bad)
		}
	}
	if got := open().ClipSpan(); got != (ClipSpan{Before: 0, After: 10}) {
		t.Errorf("the choice was lost: %+v", got)
	}
	if from, to := (ClipSpan{3, 2}).around(at(10), at(11)); !from.Equal(at(7)) || !to.Equal(at(13)) {
		t.Error(from, to)
	}
}

func TestReactionsAndPauses(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "doggofon.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	h := NewHub(t.Context(), db, nil, "", t.TempDir(), nil)
	var told []string
	var updates []Update
	h.Notify = func(n Notice) { told = append(told, n.Kind) }
	h.Follow = func(u Update) { updates = append(updates, u) }
	s, err := db.StartSession(time.Now(), 0)
	if err != nil {
		t.Fatal(err)
	}
	h.session, h.started = &s, true
	for _, r := range []string{"cough", "sneeze"} {
		if err := h.SetRule(r, ReactNotify); err != nil {
			t.Fatal(err)
		}
	}
	_ = h.SetRule("dog", ReactCount)
	c := &watched{Camera: store.Camera{ID: "a", Name: "A"}, tracker: NewTracker(h.tuning), stored: map[*Episode]*store.Event{}, reacted: map[*Episode]bool{}}
	c.tracker.OnOpen = func(e *Episode) { h.opened(c, e) }
	c.tracker.OnName = func(e *Episode) { h.react(c, e) }
	h.cameras["a"] = c
	now := time.Now()
	play := func(r sound.Result) {
		now = now.Add(time.Second)
		r.Level = -40
		c.tracker.Motion(now, 0)
		c.tracker.Sound(now, r)
		h.follow(now)
	}
	play(sound.Result{})
	play(sound.Result{Heard: "dog", Vague: true}) // only counted
	play(sound.Result{Heard: "bark"})             // the vague sound gets its name
	play(sound.Result{Heard: "howl"})             // too soon after the bark
	play(sound.Result{Others: []string{"cough"}}) // on its own clock
	play(sound.Result{Others: []string{"sneeze"}})
	if want := []string{"bark", "cough", "sneeze"}; len(told) != 3 || told[0] != want[0] || told[1] != want[1] || told[2] != want[2] {
		t.Errorf("told %v", told)
	}
	if len(updates) < 3 || !updates[0].Started || updates[0].Kind != MoodResting || updates[1].Started || updates[1].Kind != "dog" || updates[2].Kind != "bark" {
		t.Errorf("updates %+v", updates)
	}
}
