package server

import (
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/tyesty/doggofon/internal/sound"
	"github.com/tyesty/doggofon/internal/store"
	"github.com/tyesty/doggofon/internal/watch"
)

const (
	// shortest sessions say nothing about how the dog copes.
	shortest = time.Minute
	// knownShare is how much of a session Doggofon must have seen and heard for it to count.
	knownShare = 0.8
	// maxCues is how many triggers are listed.
	maxCues = 8
)

// pointJSON is one session on the curve.
type pointJSON struct {
	ID      int64     `json:"id"`
	Start   time.Time `json:"start"`
	Name    string    `json:"name"`
	Seconds int       `json:"seconds"`
	Percent int       `json:"percent"`
	// Quiet is how long it took until the first dog sound, or the whole time when there was none.
	Quiet int `json:"quiet"`
	// Silent is set when there was no dog sound at all: the dog may have managed even longer.
	Silent bool `json:"silent"`
	// Settled is how long it took until the dog came to rest, or the whole time when it never did;
	// nil when nobody can say.
	Settled *int `json:"settled"`
	// Restless is set when the dog never came to rest: it would have taken even longer.
	Restless bool `json:"restless"`
}

// weekJSON sums up the sessions of a week by their median.
type weekJSON struct {
	Start    time.Time `json:"start"`
	Sessions int       `json:"sessions"`
	Percent  int       `json:"percent"`
	Quiet    int       `json:"quiet"`
	Settled  *int      `json:"settled"`
}

// triggerJSON is how often something was noticed shortly before the dog made a sound.
type triggerJSON struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

type progressJSON struct {
	Sessions []pointJSON `json:"sessions"`
	Weeks    []weekJSON  `json:"weeks"`
	// Skipped sessions were too short or had too many gaps to compare them.
	Skipped int `json:"skipped"`
	// Sounds is how many bouts of dog sounds there were, Unclear how many of them came out of nothing.
	Sounds   int           `json:"sounds"`
	Unclear  int           `json:"unclear"`
	Triggers []triggerJSON `json:"triggers"`
	Labels   []triggerJSON `json:"labels"`
}

func monday(t time.Time) time.Time {
	t = t.Local()
	return time.Date(t.Year(), t.Month(), t.Day()-(int(t.Weekday())+6)%7, 0, 0, 0, 0, t.Location())
}

func median(list []int) int {
	sort.Ints(list)
	n := len(list)
	if n%2 == 1 {
		return list[n/2]
	}
	return (list[n/2-1] + list[n/2]) / 2
}

// grouped returns all finished sessions, oldest first, and the events of each.
func (s *Server) grouped() ([]store.Session, map[int64][]store.Event, error) {
	all, err := s.db.Sessions(-1)
	if err != nil {
		return nil, nil, err
	}
	all = slices.DeleteFunc(all, func(v store.Session) bool { return v.End.IsZero() })
	slices.Reverse(all)
	list, err := s.db.AllEvents()
	if err != nil {
		return nil, nil, err
	}
	events := map[int64][]store.Event{}
	for _, e := range slices.Backward(list) {
		events[e.SessionID] = append(events[e.SessionID], e)
	}
	return all, events, nil
}

func quiet(m watch.Summary) int {
	if m.FirstSound < 0 {
		return m.Seconds
	}
	return m.FirstSound
}

// settled is the time until the dog came to rest, as far as anybody can say.
func settled(m watch.Summary) *int {
	switch {
	case m.Settled >= 0:
		return &m.Settled
	case m.Restless:
		return &m.Seconds
	}
	return nil
}

func (s *Server) getProgress(lang string) (progressJSON, error) {
	out := progressJSON{Sessions: []pointJSON{}, Weeks: []weekJSON{}, Triggers: []triggerJSON{}, Labels: []triggerJSON{}}
	all, events, err := s.grouped()
	if err != nil {
		return out, err
	}
	type week struct{ percent, quiet, settled []int }
	weeks := map[time.Time]*week{}
	cues, labels := map[string]int{}, map[string]int{}
	for _, v := range all {
		for _, e := range watch.Bouts(events[v.ID]) {
			if !sound.IsDog(e.Kind) {
				continue
			}
			out.Sounds++
			if len(e.Before) == 0 {
				out.Unclear++
			}
			for _, c := range e.Before {
				cues[kindName(lang, c.Kind)]++
			}
			for _, l := range e.Labels {
				labels[l]++
			}
		}
		m := s.summarize(v, events[v.ID])
		if v.End.Sub(v.Start) < shortest || float64(m.Unknown) > (1-knownShare)*float64(m.Seconds) {
			out.Skipped++
			continue
		}
		out.Sessions = append(out.Sessions, pointJSON{v.ID, v.Start, v.Name, m.Seconds, m.Percent, quiet(m), m.FirstSound < 0, settled(m), m.Restless})
		w := weeks[monday(v.Start)]
		if w == nil {
			w = &week{}
			weeks[monday(v.Start)] = w
		}
		w.percent, w.quiet = append(w.percent, m.Percent), append(w.quiet, quiet(m))
		if n := settled(m); n != nil {
			w.settled = append(w.settled, *n)
		}
	}
	for start, w := range weeks {
		j := weekJSON{start, len(w.quiet), median(w.percent), median(w.quiet), nil}
		if len(w.settled) > 0 {
			n := median(w.settled)
			j.Settled = &n
		}
		out.Weeks = append(out.Weeks, j)
	}
	sort.Slice(out.Weeks, func(i, j int) bool { return out.Weeks[i].Start.Before(out.Weeks[j].Start) })
	out.Triggers, out.Labels = ranked(cues), ranked(labels)
	return out, nil
}

func ranked(m map[string]int) []triggerJSON {
	out := []triggerJSON{}
	for k, n := range m {
		out = append(out, triggerJSON{k, n})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Name < out[j].Name
	})
	return out[:min(len(out), maxCues)]
}

func (s *Server) progress(w http.ResponseWriter, r *http.Request) {
	out, err := s.getProgress(lang(r))
	if err != nil {
		failErr(w, err)
		return
	}
	reply(w, out)
}

// suggester proposes a label for a sound of the dog: what people called it after the same noise
// before, or else the noise itself.
func (s *Server) suggester(lang string) (func(watch.Bout) string, error) {
	all, err := s.allBouts()
	if err != nil {
		return nil, err
	}
	used := map[string]map[string]int{}
	for _, e := range all {
		for _, c := range e.Before {
			for _, l := range e.Labels {
				if used[c.Kind] == nil {
					used[c.Kind] = map[string]int{}
				}
				used[c.Kind][l]++
			}
		}
	}
	return func(e watch.Bout) string {
		if len(e.Before) == 0 || len(e.Labels) > 0 {
			return ""
		}
		for _, c := range e.Before {
			if best := ranked(used[c.Kind]); len(best) > 0 {
				return best[0].Name
			}
		}
		return kindName(lang, e.Before[0].Kind)
	}, nil
}

const (
	settingGoal = "training_goal"
	maxGoal     = 12 * 60 * 60 // seconds
	defaultGoal = 2 * 60 * 60
)

type trialJSON struct {
	ID     int64     `json:"id"`
	Start  time.Time `json:"start"`
	Target int       `json:"target"`
	Lasted int       `json:"lasted"`
	// First is the time of the first dog sound, -1 for none.
	First int `json:"first"`
}

type trainingJSON struct {
	Goal   int    `json:"goal"`
	Next   int    `json:"next"`
	Reason string `json:"reason"`
	Best   int    `json:"best"`
	// Trials are the latest trainings, newest first.
	Trials []trialJSON `json:"trials"`
}

func (s *Server) goal() (int, error) {
	raw, err := s.db.Setting(settingGoal)
	if err != nil {
		return 0, err
	}
	goal := 0
	if _, err := fmt.Sscan(raw, &goal); err != nil || goal <= 0 {
		return defaultGoal, nil
	}
	return goal, nil
}

func (s *Server) getTraining() (trainingJSON, error) {
	out := trainingJSON{Trials: []trialJSON{}}
	goal, err := s.goal()
	if err != nil {
		return out, err
	}
	all, events, err := s.grouped()
	if err != nil {
		return out, err
	}
	sec := func(n int) time.Duration { return time.Duration(n) * time.Second }
	var trials []watch.Trial
	var known []time.Duration
	for _, v := range all {
		m := s.summarize(v, events[v.ID])
		if v.Target == 0 {
			if v.End.Sub(v.Start) >= shortest && float64(m.Unknown) <= (1-knownShare)*float64(m.Seconds) {
				known = append(known, sec(quiet(m)))
			}
			continue
		}
		trials = append(trials, watch.Trial{Target: v.Target, Lasted: v.End.Sub(v.Start), First: sec(m.FirstSound), Unknown: sec(m.Unknown)})
		out.Trials = append(out.Trials, trialJSON{v.ID, v.Start, int(v.Target / time.Second), m.Seconds, m.FirstSound})
	}
	slices.Reverse(out.Trials)
	out.Trials = out.Trials[:min(len(out.Trials), 10)]
	step := watch.NextStep(sec(goal), trials, known)
	out.Goal, out.Next, out.Reason, out.Best = goal, int(step.Next/time.Second), step.Reason, int(step.Best/time.Second)
	return out, nil
}

func (s *Server) training(w http.ResponseWriter, r *http.Request) {
	out, err := s.getTraining()
	if err != nil {
		failErr(w, err)
		return
	}
	reply(w, out)
}

func (s *Server) setTraining(w http.ResponseWriter, r *http.Request) {
	var in struct{ Goal int }
	if !decode(w, r, &in) {
		return
	}
	if in.Goal < 60 || in.Goal > maxGoal {
		fail(w, http.StatusBadRequest, "bad_goal")
		return
	}
	if err := s.db.SetSetting(settingGoal, fmt.Sprint(in.Goal)); err != nil {
		failErr(w, err)
		return
	}
	s.training(w, r)
}

func (s *Server) mcpProgress(mcpArgs) (string, error) {
	p, err := s.getProgress("en")
	if err != nil {
		return "", err
	}
	if len(p.Weeks) == 0 {
		return "Nothing to compare yet.", nil
	}
	var b strings.Builder
	for _, w := range p.Weeks[max(0, len(p.Weeks)-12):] {
		fmt.Fprintf(&b, "Week from %s: %d sessions, median calm %d %%, median time until the first dog sound (or until the end, if there was none) %s", w.Start.Format("02.01.2006"), w.Sessions, w.Percent, seconds(w.Quiet))
		if w.Settled != nil {
			fmt.Fprintf(&b, ", median time until the dog came to rest (or until the end, if it never did) %s", seconds(*w.Settled))
		}
		b.WriteString("\n")
	}
	if p.Skipped > 0 {
		fmt.Fprintf(&b, "%d sessions were left out: under a minute, or too much without signal.\n", p.Skipped)
	}
	fmt.Fprintf(&b, "Dog sounds in all sessions: %d bouts, %d of them without anything noticed before.\n", p.Sounds, p.Unclear)
	for _, t := range p.Triggers {
		fmt.Fprintf(&b, "Noticed up to a minute before: %s, %d times\n", strings.ToLower(t.Name), t.Count)
	}
	for _, t := range p.Labels {
		fmt.Fprintf(&b, "Labelled by people: %q, %d times\n", t.Name, t.Count)
	}
	return b.String(), nil
}

// reasons say in words why the next training is as long as it is.
var reasons = map[string]string{
	watch.StepFirst: "no training yet, a careful start", watch.StepCalm: "the last one went well, so a little longer", watch.StepEasy: "several went well, a short one in between",
	watch.StepSound: "the dog was heard before the time was up, so shorter", watch.StepEarly: "the last one ended before its time, so the same again",
	watch.StepBlind: "Doggofon missed too much of the last one, so the same again", watch.StepReached: "the goal is reached",
}

func (s *Server) mcpTraining(mcpArgs) (string, error) {
	t, err := s.getTraining()
	if err != nil {
		return "", err
	}
	out := fmt.Sprintf("Goal: %s. Next training: %s (%s). Longest training without a dog sound: %s.\n", seconds(t.Goal), seconds(t.Next), reasons[t.Reason], seconds(t.Best))
	for _, v := range t.Trials {
		first := "no dog sound"
		if v.First >= 0 {
			first = "first dog sound after " + seconds(v.First)
		}
		out += fmt.Sprintf("Session %d, %s: target %s, lasted %s, %s\n", v.ID, clock(v.Start), seconds(v.Target), seconds(v.Lasted), first)
	}
	return out, nil
}
