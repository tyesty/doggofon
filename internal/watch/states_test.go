package watch

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/tyesty/doggofon/internal/store"
)

// strict counts walking around as restless.
var strict = States{Profile: ProfileStrict}

func ep(kind string, from, to float64) Episode {
	return Episode{Kind: kind, Start: at(from), End: at(to), Dog: kind == KindMoving}
}

func TestProfiles(t *testing.T) {
	for profile, calm := range map[string]string{
		"": "moving", ProfileStrict: "", ProfileBalanced: "moving", ProfileTolerant: "whine dog moving", ProfileOwn: "bark",
	} {
		s := States{Profile: profile, Calm: map[string]bool{"bark": true, KindMoving: false}}
		var got []string
		for _, k := range Rated() {
			if s.IsCalm(k) {
				got = append(got, k)
			}
		}
		if g := strings.Join(got, " "); g != calm {
			t.Errorf("%q: calm is %q, want %q", profile, g, calm)
		}
		if !s.IsCalm(MoodResting) || !s.IsCalm(MoodAsleep) || s.IsCalm(MoodUnknown) || s.IsCalm(KindNoPicture) {
			t.Errorf("%q: rest is always calm, no signal never", profile)
		}
	}
}

func TestWhatAProfileDoesToTheNumbers(t *testing.T) {
	list := []Episode{ep(KindMoving, 0, 500), ep("whine", 500, 600), ep("bark", 600, 700), ep(KindNoPicture, 900, 1000), ep(KindMoving, 900, 1000)}
	for profile, want := range map[string]int{ProfileStrict: 200, ProfileBalanced: 700, ProfileTolerant: 800} {
		if s := (States{Profile: profile}).Summarize(t0, at(1000), list); s.Calm != want || s.Unknown != 100 {
			t.Errorf("%s: %d s calm, want %d; %d s unknown", profile, s.Calm, want, s.Unknown)
		}
	}
}

func TestWhenAStateApplies(t *testing.T) {
	howls := []Episode{ep("howl", 60, 61), ep("howl", 200, 201), ep("howl", 400, 401), ep("howl", 5000, 5001)}
	walk := []Episode{ep(KindMoving, 100, 400), ep(KindMoving, 430, 1100), ep(KindMoving, 2000, 2300)}
	stranger := []Episode{{Kind: KindMoving, Start: at(0), End: at(3000)}}
	for name, c := range map[string]struct {
		state State
		list  []Episode
		want  []Span
	}{
		"often enough":      {State{When: []string{"howl"}, Times: 3, Minutes: 10}, howls, []Span{{at(400), at(660)}}},
		"not often enough":  {State{When: []string{"howl"}, Times: 4, Minutes: 10}, howls, nil},
		"too far apart":     {State{When: []string{"howl"}, Times: 3, Minutes: 5}, howls, nil},
		"long enough":       {State{When: []string{KindMoving}, Minutes: 15}, walk, []Span{{at(1000), at(1100)}}},
		"at once":           {State{When: []string{"howl"}}, howls[:1], []Span{{at(60), at(61)}}},
		"not the dog":       {State{When: []string{KindMoving}, Minutes: 1}, stranger, nil},
		"rest":              {State{When: []string{MoodResting}, Minutes: 45}, howls, []Span{{at(401 + 2700), at(5000)}}},
		"no rest in a gap":  {State{When: []string{MoodResting}, Minutes: 45}, []Episode{ep(KindNoPicture, 2000, 4000)}, nil},
		"any of them count": {State{When: []string{"howl", "bark"}, Times: 2, Minutes: 1}, []Episode{ep("howl", 10, 11), ep("bark", 30, 31)}, []Span{{at(30), at(70)}}},
	} {
		if got := c.state.spans(t0, at(6000), c.list); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

func TestAnOwnStateChangesTheCalm(t *testing.T) {
	list := []Episode{ep(KindMoving, 0, 1200)}
	s := States{Own: []State{{ID: 1, Name: "Restless", When: []string{KindMoving}, Minutes: 15}}}
	if got := s.Summarize(t0, at(1200), list); got.Calm != 900 || len(got.Own) != 1 || got.Own[0].Seconds != 300 {
		t.Errorf("%+v", got)
	}
	// The first one wins, and nothing beats a missing signal.
	s.Own = append([]State{{ID: 2, Name: "Fine", When: []string{KindMoving}, Calm: true}}, s.Own...)
	if got := s.Summarize(t0, at(1200), append(list, ep(KindNoPicture, 1000, 1200))); got.Calm != 1000 {
		t.Errorf("%d s calm, want 1000", got.Calm)
	}
}

func TestACameraThatStayedOffSaysNothing(t *testing.T) {
	gap := func(camera string, from, to float64) Episode {
		return Episode{Kind: KindNoPicture, Camera: camera, Start: at(from), End: at(to)}
	}
	for name, c := range map[string]struct {
		list          []Episode
		cameras, left int
	}{
		"one stayed off":    {[]Episode{gap("a", 0, 500), gap("a", 502, 1000), gap("b", 100, 200)}, 2, 1},
		"all stayed off":    {[]Episode{gap("a", 0, 1000), gap("b", 0, 1000)}, 2, 2},
		"the only one":      {[]Episode{gap("a", 0, 1000)}, 1, 1},
		"it came late":      {[]Episode{gap("a", 0, 900)}, 2, 1},
		"it went off early": {[]Episode{gap("a", 60, 1000)}, 2, 1},
	} {
		if got := Working(t0, at(1000), c.list, c.cameras); len(got) != c.left {
			t.Errorf("%s: %d left, want %d", name, len(got), c.left)
		}
	}
}

func TestSavingStates(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "doggofon.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	good := State{Name: " Stressed ", When: []string{"howl"}, Times: 3, Minutes: 10}
	s, err := States{Profile: ProfileStrict, Own: []State{good, good}}.save(db, States{})
	if err != nil || s.Own[0].ID != 1 || s.Own[1].ID != 2 || s.Own[0].Name != "Stressed" {
		t.Fatalf("%+v %v", s, err)
	}
	if err := db.SetReaction("state-2", ReactNotify); err != nil {
		t.Fatal(err)
	}
	// A new state must not inherit the message of a deleted one.
	s.Own = append(s.Own[:1:1], good)
	if s, err = s.save(db, s2(s)); err != nil || s.Own[1].ID != 3 {
		t.Fatalf("%+v %v", s, err)
	}
	if m, _ := db.Reactions(); m["state-2"] != "" {
		t.Error("the choice of a deleted state is still there")
	}
	if got, err := LoadStates(db); err != nil || got.Profile != ProfileStrict || len(got.Own) != 2 {
		t.Errorf("%+v %v", got, err)
	}
	for name, bad := range map[string]States{
		"profile":     {Profile: "x"},
		"kind":        {Calm: map[string]bool{"cough": true}},
		"no name":     {Own: []State{{Name: " ", When: []string{"howl"}}}},
		"no trigger":  {Own: []State{{Name: "a"}}},
		"trigger":     {Own: []State{{Name: "a", When: []string{"cough"}}}},
		"once":        {Own: []State{{Name: "a", When: []string{"howl"}, Times: 1, Minutes: 5}}},
		"no time":     {Own: []State{{Name: "a", When: []string{"howl"}, Times: 2}}},
		"often rests": {Own: []State{{Name: "a", When: []string{MoodResting}, Times: 2, Minutes: 5}}},
		"unknown id":  {Own: []State{{ID: 9, Name: "a", When: []string{"howl"}}}},
		"too many":    {Own: slices.Repeat([]State{good}, MaxStates+1)},
	} {
		if _, err := bad.save(db, s); err != ErrState {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, x := range Templates() {
		x.Name = "x"
		if _, err := x.check(); err != nil {
			t.Errorf("template %s: %v", x.ID, err)
		}
	}
}

// s2 is what was stored before, with the state that is about to go.
func s2(s States) States {
	s.Own = []State{s.Own[0], {ID: 2, Name: "x", When: []string{"howl"}}}
	return s
}

func TestNoReactionIsWithoutAName(t *testing.T) {
	for _, r := range defaultRules(State{ID: 1, Name: "Mine"}) {
		if slices.Contains(r.Choices, "") || !slices.Contains(r.Choices, r.Value) {
			t.Errorf("%s: %q", r.Kind, r.Choices)
		}
	}
}
