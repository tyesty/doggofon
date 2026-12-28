package watch

import (
	"sort"
	"time"
)

// Trial is one finished training.
type Trial struct {
	Target, Lasted time.Duration
	// First is when the first dog sound came, negative for none.
	First time.Duration
	// Unknown is how long Doggofon was blind or deaf.
	Unknown time.Duration
}

// Why the next training is as long as it is.
const (
	StepFirst   = "first"   // nothing tried yet
	StepCalm    = "calm"    // it went well, so a little longer
	StepEasy    = "easy"    // it went well several times, a short one in between
	StepSound   = "sound"   // the dog was upset, so shorter than what it managed
	StepEarly   = "early"   // ended before the target, once more
	StepBlind   = "blind"   // Doggofon missed too much to judge, once more
	StepReached = "reached" // the goal is reached
)

// Step is the suggestion for the next training.
type Step struct {
	Next   time.Duration
	Reason string
	// Best is the longest training without a dog sound.
	Best time.Duration
}

const (
	trainMin   = time.Minute
	trainStart = 2 * time.Minute
	trainMost  = 30 * time.Minute // for the very first one and for each increase
	// easyAfter good ones in a row comes a short one: a dog learns best when it does not get
	// harder every time.
	easyAfter = 3
)

// NextStep suggests how long the next training should last. Known are the times until the first
// dog sound of ordinary sessions; they only serve for the very first training.
func NextStep(goal time.Duration, trials []Trial, known []time.Duration) Step {
	level := trainStart
	if len(known) > 0 {
		sort.Slice(known, func(i, j int) bool { return known[i] < known[j] })
		level = min(known[len(known)/2]*7/10, trainMost)
	}
	level = clampStep(level, goal)
	s := Step{Next: level, Reason: StepFirst}
	row := 0
	for _, t := range trials {
		calm := t.First < 0 || t.First >= t.Target
		switch {
		case !calm:
			// Also when it was a short one or Doggofon was blind for a while: that sound was real.
			level, row = clampStep(min(level, t.First*7/10), goal), 0
			s.Next, s.Reason = level, StepSound
		case t.Unknown > t.Lasted/10:
			s.Next, s.Reason = level, StepBlind
		case t.Lasted < t.Target*95/100:
			s.Next, s.Reason = level, StepEarly
		default:
			s.Best = max(s.Best, t.Target)
			row++
			if t.Target >= goal {
				level = goal
				s.Next, s.Reason = goal, StepReached
				continue
			}
			if t.Target >= level*95/100 {
				level = clampStep(level+min(max(level/5, trainMin), trainMost), goal)
			}
			s.Next, s.Reason = level, StepCalm
			if row%(easyAfter+1) == easyAfter {
				s.Next, s.Reason = clampStep(level*6/10, goal), StepEasy
			}
		}
	}
	return s
}

// clampStep keeps a length within limits and rounds it to something people would say.
func clampStep(d, goal time.Duration) time.Duration {
	unit := 30 * time.Second
	switch {
	case d >= time.Hour:
		unit = 5 * time.Minute
	case d >= 10*time.Minute:
		unit = time.Minute
	}
	return min(max(d.Round(unit), trainMin), max(goal, trainMin))
}
