package watch

import (
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/tyesty/doggofon/internal/sound"
	"github.com/tyesty/doggofon/internal/store"
)

const (
	settingStates = "states"
	// ownPrefix marks the kind of a state that people made themselves.
	ownPrefix = "state-"
	// lastPause is the longest pause in something that goes on "without a break".
	lastPause = time.Minute

	// The limits keep the list readable and the numbers sensible.
	MaxStates  = 12
	MaxMinutes = 180
	MaxTimes   = 20
	maxName    = 40
)

// ErrState means that a state makes no sense.
var ErrState = errors.New("bad state")

// State is something people want to know about, made of what Doggofon notices about the dog.
type State struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	// When are the kinds it is about; any of them will do.
	When []string `json:"when"`
	// Times 0: one of them goes on for Minutes, or at once with Minutes 0.
	// Otherwise: they begin this many times within Minutes.
	Times   int `json:"times"`
	Minutes int `json:"minutes"`
	// Calm tells whether the time counts as calm.
	Calm bool `json:"calm"`
}

// Kind is what the state is called where a mood or a rule is expected.
func (s State) Kind() string { return ownPrefix + strconv.Itoa(s.ID) }

// IsOwn tells whether a kind is a state that people made themselves.
func IsOwn(kind string) bool { return strings.HasPrefix(kind, ownPrefix) }

// States says what people regard as calm. The first of their own states that applies wins over
// all others, and those over the single things that Doggofon notices.
type States struct {
	// Profile is one of Profiles, empty for the usual one.
	Profile string `json:"profile"`
	// Calm holds what people decided themselves, for ProfileOwn. It is kept with the other profiles.
	Calm map[string]bool `json:"calm"`
	Own  []State         `json:"own"`
	// Next is the next free ID, so that a new state never inherits anything from a deleted one.
	Next int `json:"next"`
}

const (
	ProfileStrict   = "strict"
	ProfileBalanced = "balanced"
	ProfileTolerant = "tolerant"
	// ProfileOwn leaves every single decision to people.
	ProfileOwn = "own"
)

// Profiles are the ready-made answers to what counts as calm, from strict to tolerant.
func Profiles() []string {
	return []string{ProfileStrict, ProfileBalanced, ProfileTolerant, ProfileOwn}
}

// profileCalm is what counts as calm in a profile besides resting.
var profileCalm = map[string][]string{
	ProfileBalanced: {KindMoving},
	ProfileTolerant: {KindMoving, "whine", "dog"},
}

// Template is a state that people can start from. Its name is in the texts.
type Template struct {
	ID string
	State
	Notify bool
}

// Templates returns states that are useful for many dogs.
func Templates() []Template {
	return []Template{
		{"stressed", State{When: []string{"howl"}, Times: 3, Minutes: 10}, true},
		{"restless", State{When: []string{KindMoving}, Minutes: 15}, false},
		{"alert", State{When: []string{"bark"}, Times: 5, Minutes: 10}, true},
		{"relaxed", State{When: []string{MoodResting}, Minutes: 45, Calm: true}, false},
	}
}

// Rated are the kinds for which people decide whether they are calm.
func Rated() []string {
	var out []string
	for _, g := range sound.Groups() {
		if g.Dog {
			out = append(out, g.ID)
		}
	}
	return append(out, KindMoving)
}

// Conditions are the kinds a state can be about.
func Conditions() []string { return append(Rated(), MoodResting) }

// IsCalm tells whether a kind counts as calm. Without a signal nobody knows, so that never does.
func (s States) IsCalm(kind string) bool {
	if IsOwn(kind) {
		i := slices.IndexFunc(s.Own, func(o State) bool { return o.Kind() == kind })
		return i >= 0 && s.Own[i].Calm
	}
	if kind == MoodResting || kind == MoodAsleep {
		return true
	}
	profile := s.Profile
	if profile == ProfileOwn {
		if calm, ok := s.Calm[kind]; ok {
			return calm
		}
	}
	if profile == "" || profile == ProfileOwn {
		profile = ProfileBalanced
	}
	return slices.Contains(profileCalm[profile], kind)
}

// check tidies up a state.
func (s State) check() (State, error) {
	s.Name = strings.TrimSpace(s.Name)
	n := utf8.RuneCountInString(s.Name)
	var when []string
	for _, k := range Conditions() { // in a fixed order and without repeats
		if slices.Contains(s.When, k) {
			when = append(when, k)
		}
	}
	known := !slices.ContainsFunc(s.When, func(k string) bool { return !slices.Contains(when, k) })
	switch {
	case n == 0 || n > maxName || strings.ContainsFunc(s.Name, unicode.IsControl),
		len(when) == 0 || !known,
		s.Minutes < 0 || s.Minutes > MaxMinutes,
		s.Times != 0 && (s.Times < 2 || s.Times > MaxTimes || s.Minutes == 0 || slices.Contains(when, MoodResting)):
		return s, ErrState
	}
	s.When = when
	return s, nil
}

// LoadStates reads what people decided.
func LoadStates(db *store.Store) (States, error) {
	s := States{Next: 1}
	raw, err := db.Setting(settingStates)
	if err != nil || raw == "" {
		return s, err
	}
	err = json.Unmarshal([]byte(raw), &s)
	return s, err
}

// save checks and stores the states. New ones get an ID.
func (s States) save(db *store.Store, old States) (States, error) {
	if s.Profile != "" && !slices.Contains(Profiles(), s.Profile) {
		return old, ErrState
	}
	out := States{Profile: s.Profile, Calm: map[string]bool{}, Next: max(old.Next, 1)}
	for k, v := range s.Calm {
		if !slices.Contains(Rated(), k) {
			return old, ErrState
		}
		out.Calm[k] = v
	}
	if len(s.Own) > MaxStates {
		return old, ErrState
	}
	seen := map[int]bool{}
	for _, o := range s.Own {
		o, err := o.check()
		if err != nil {
			return old, err
		}
		if o.ID == 0 {
			o.ID = out.Next
			out.Next++
		} else if !slices.ContainsFunc(old.Own, func(p State) bool { return p.ID == o.ID }) {
			return old, ErrState
		}
		if seen[o.ID] {
			return old, ErrState
		}
		seen[o.ID] = true
		out.Own = append(out.Own, o)
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return old, err
	}
	if err := db.SetSetting(settingStates, string(raw)); err != nil {
		return old, err
	}
	for _, o := range old.Own {
		if !seen[o.ID] {
			if err := db.ForgetReaction(o.Kind()); err != nil {
				return out, err
			}
		}
	}
	return out, nil
}

// at is the stretch of an episode inside of start and end. Even a single short bark takes a second.
func (e Episode) at(start, end time.Time) Span {
	s := Span{later(e.Start, start), earlier(e.End, end)}
	if !s.End.After(s.Start) {
		s.End = s.Start.Add(time.Second)
	}
	return s
}

// clear tells whether an episode surely is the dog walking around or making a sound.
func (e Episode) clear() bool { return e.Kind == KindMoving && e.Dog || sound.IsDog(e.Kind) }

// spans returns when the state applies between start and end.
func (s State) spans(start, end time.Time, episodes []Episode) []Span {
	resting := slices.Contains(s.When, MoodResting)
	var list, not []Span
	for _, e := range episodes {
		if e.clear() && slices.Contains(s.When, e.Kind) {
			list = append(list, e.at(start, end))
		}
		if e.clear() || IsGap(e.Kind) {
			not = append(not, e.at(start, end))
		}
	}
	if resting {
		list = append(list, without([]Span{{start, end}}, not)...)
	}
	list = merge(list)
	within := time.Duration(s.Minutes) * time.Minute
	var out []Span
	if s.Times > 0 {
		list = joined(list, boutGap)
		for i := s.Times - 1; i < len(list); i++ {
			if first := list[i-s.Times+1].Start; list[i].Start.Sub(first) <= within {
				out = append(out, Span{list[i].Start, earlier(end, later(first.Add(within), list[i].End))})
			}
		}
		return merge(out)
	}
	for _, x := range joined(list, s.pause()) {
		if x.End.Sub(x.Start) >= within {
			out = append(out, Span{x.Start.Add(within), x.End})
		}
	}
	return out
}

// pause is how long the state may be interrupted. Rest is over with the first bark.
func (s State) pause() time.Duration {
	if s.Minutes == 0 || s.Times > 0 || slices.Contains(s.When, MoodResting) {
		return 0
	}
	return lastPause
}

// now returns the first own state that applies at the moment.
func (s States) now(start, now time.Time, episodes []Episode) (State, bool) {
	for _, o := range s.Own {
		spans := o.spans(start, now, episodes)
		if n := len(spans); n > 0 && now.Sub(spans[n-1].End) <= o.pause() {
			return o, true
		}
	}
	return State{}, false
}

// calmSpans returns the time that counts as calm. Without brief, getting up for a moment is left out,
// because also a sleeping dog turns over.
func (s States) calmSpans(start, end time.Time, episodes []Episode, brief bool) []Span {
	calm := []Span{{start, end}}
	var good, bad, gaps []Span
	for _, e := range episodes {
		x := e.at(start, end)
		switch {
		case IsGap(e.Kind):
			gaps = append(gaps, x)
		case e.Kind != KindMoving && !sound.IsDog(e.Kind):
			// Somebody else's cough says nothing about the dog.
		case s.IsCalm(e.Kind):
			good = append(good, x)
		case brief || e.Kind != KindMoving || e.End.Sub(e.Start) >= turningOver:
			bad = append(bad, x)
		}
	}
	// What is restless wins over what is calm at the same time, and people's own states over both.
	calm = without(merge(append(calm, good...)), bad)
	for _, o := range slices.Backward(s.Own) {
		if x := o.spans(start, end, episodes); o.Calm {
			calm = merge(append(calm, x...))
		} else {
			calm = without(calm, x)
		}
	}
	return without(calm, gaps)
}

// joined connects sorted spans with at most pause between them.
func joined(spans []Span, pause time.Duration) []Span {
	var out []Span
	for _, x := range spans {
		if n := len(out); n > 0 && x.Start.Sub(out[n-1].End) <= pause {
			out[n-1].End = later(out[n-1].End, x.End)
			continue
		}
		out = append(out, x)
	}
	return out
}

// without cuts spans out of others, which must be sorted and must not overlap.
func without(spans, cut []Span) []Span {
	cut = merge(cut)
	var out []Span
	for _, x := range spans {
		for _, c := range cut {
			if !c.End.After(x.Start) {
				continue
			}
			if !c.Start.Before(x.End) {
				break
			}
			if c.Start.After(x.Start) {
				out = append(out, Span{x.Start, c.Start})
			}
			x.Start = c.End
		}
		if x.End.After(x.Start) {
			out = append(out, x)
		}
	}
	return out
}

const (
	// seam is what may lie between two gaps of a camera that never worked, for example when Doggofon
	// started again. slack is how old the last entry of a running session may be.
	seam  = 5 * time.Second
	slack = 15 * time.Second
)

// Working leaves out the gaps of cameras that never delivered anything between start and end, such
// as a tablet that stayed switched off. They say nothing about the others. cameras is how many
// there are; when none of them worked, everything stays unknown.
func Working(start, end time.Time, episodes []Episode, cameras int) []Episode {
	gaps := map[string][]Span{}
	for _, e := range episodes {
		if IsGap(e.Kind) {
			gaps[e.Camera] = append(gaps[e.Camera], e.at(start, end))
		}
	}
	dead := map[string]bool{}
	for id, list := range gaps {
		list = joined(merge(list), seam)
		if len(list) == 1 && list[0].Start.Sub(start) <= seam && end.Sub(list[0].End) <= slack && end.Sub(start) > 2*slack {
			dead[id] = true
		}
	}
	if len(dead) == 0 || len(dead) >= cameras {
		return episodes
	}
	return slices.DeleteFunc(slices.Clone(episodes), func(e Episode) bool { return IsGap(e.Kind) && dead[e.Camera] })
}

// States returns what people decided.
func (h *Hub) States() States {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.states
}

// SetStates changes what counts as calm and which states there are, from now on and for all
// sessions so far.
func (h *Hub) SetStates(s States) (States, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	out, err := s.save(h.db, h.states)
	if err != nil {
		return h.states, err
	}
	h.states = out
	return out, h.loadRules()
}

// past returns all that was noticed in this session, including what still goes on.
func (h *Hub) past(now time.Time) []Episode {
	list := slices.Clone(h.closedOnes)
	for _, c := range h.cameras {
		for _, e := range c.tracker.Open() {
			x := *e
			x.Camera, x.End = c.ID, now
			list = append(list, x)
		}
	}
	return Working(h.session.Start, now, list, len(h.cameras))
}

// rate adds to the mood what people decided about it.
func (h *Hub) rate(m Mood, now time.Time) Mood {
	m.Calm = h.states.IsCalm(m.Kind)
	if h.session == nil || len(h.states.Own) == 0 {
		return m
	}
	o, ok := h.states.now(h.session.Start, now, h.past(now))
	if !ok || m.Kind == MoodUnknown && o.Calm {
		return m // without a signal nothing is calm
	}
	since := now
	if h.mood.Kind == o.Kind() {
		since = h.mood.Since
	}
	return Mood{Kind: o.Kind(), Since: since, Name: o.Name, Calm: o.Calm}
}

// Episodes turns stored events into episodes.
func Episodes(events []store.Event) []Episode {
	list := make([]Episode, len(events))
	for i, e := range events {
		list[i] = Episode{Kind: e.Kind, Start: e.Start, End: e.End, Hits: e.Hits, Peak: e.Peak, Camera: e.CameraID, Dog: e.Dog}
	}
	return list
}
