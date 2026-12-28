package watch

import (
	"errors"
	"slices"

	"github.com/tyesty/doggofon/internal/sound"
)

// What Doggofon does when it notices something; each one includes those before it.
const (
	ReactOff    = "off"
	ReactCount  = "count"  // timeline and numbers
	ReactRecord = "record" // also a clip
	ReactNotify = "notify" // also a message
)

// ErrReaction means that the kind or the reaction does not exist.
var ErrReaction = errors.New("no such reaction")

// Rule is one kind of thing Doggofon notices and what may happen then.
type Rule struct {
	Kind string `json:"kind"`
	// Group is "dog", "state" or "other".
	Group   string   `json:"group"`
	Choices []string `json:"choices"`
	Value   string   `json:"value"`
	// Name is what people called it, if it is a state of their own.
	Name string `json:"-"`
}

// defaultRules lists everything in the order people see it. What the dog does cannot be
// switched off, because the calm time would then be wrong.
func defaultRules(own ...State) []Rule {
	always := []string{ReactCount, ReactRecord, ReactNotify}
	var dog, other []Rule
	for _, g := range sound.Groups() {
		r := Rule{Kind: g.ID, Group: "other", Choices: []string{ReactOff, ReactCount, ReactRecord, ReactNotify}, Value: ReactOff}
		if g.Dog {
			r.Group, r.Choices, r.Value = "dog", always, ReactRecord
		}
		if g.Default != "" {
			r.Value = g.Default
		}
		if g.Dog {
			dog = append(dog, r)
		} else {
			other = append(other, r)
		}
	}
	state := []Rule{
		{MoodMoving, "state", always, ReactNotify, ""},
		{KindTurn, "state", []string{ReactCount, ReactRecord}, ReactCount, ""},
		{KindStir, "state", always, ReactCount, ""},
		{MoodResting, "state", []string{ReactOff, ReactNotify}, ReactNotify, ""},
		{MoodAsleep, "state", []string{ReactOff, ReactNotify}, ReactNotify, ""},
		{NoticeBattery, "state", []string{ReactOff, ReactNotify}, ReactNotify, ""},
		{NoticeReport, "state", []string{ReactOff, ReactNotify}, ReactNotify, ""},
	}
	var mine []Rule
	for _, o := range own {
		mine = append(mine, Rule{o.Kind(), "state", []string{ReactOff, ReactNotify}, ReactOff, o.Name})
	}
	return slices.Concat(dog, mine, state, other)
}

// Rules returns what Doggofon does about each kind.
func (h *Hub) Rules() []Rule {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.rules)
}

// SetRule changes what Doggofon does about a kind, from now on.
func (h *Hub) SetRule(kind, value string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	for i := range h.rules {
		r := &h.rules[i]
		if r.Kind != kind || !slices.Contains(r.Choices, value) {
			continue
		}
		if err := h.db.SetReaction(kind, value); err != nil {
			return err
		}
		r.Value = value
		return nil
	}
	return ErrReaction
}

func (h *Hub) loadRules() error {
	chosen, err := h.db.Reactions()
	if err != nil {
		return err
	}
	h.rules = defaultRules(h.states.Own...)
	for i := range h.rules {
		// A choice that no longer exists falls back to the default.
		if r := &h.rules[i]; slices.Contains(r.Choices, chosen[r.Kind]) {
			r.Value = chosen[r.Kind]
		}
	}
	return nil
}

func (h *Hub) reaction(kind string) string {
	for _, r := range h.rules {
		if r.Kind == kind {
			return r.Value
		}
	}
	return ReactCount
}

func (h *Hub) wants(kind string) bool { return h.reaction(kind) == ReactNotify }
