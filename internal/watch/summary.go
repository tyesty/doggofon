package watch

import (
	"math"
	"sort"
	"time"

	"github.com/tyesty/doggofon/internal/sound"
)

// Span is a stretch of time.
type Span struct{ Start, End time.Time }

// Total sums up one kind of episode over all cameras.
type Total struct {
	Seconds  int `json:"seconds"`
	Episodes int `json:"episodes"`
}

// Summary describes a whole session. All cameras count as one: two cameras hearing the same
// bark make one episode.
type Summary struct {
	Seconds int `json:"seconds"`
	// Calm is the time with full signal in which all was as people want it.
	Calm int `json:"calm"`
	// Percent is the calm share. It only says 100 when all of it was calm.
	Percent int `json:"percent"`
	// Unknown is the time in which at least one camera had no picture or no sound.
	Unknown int `json:"unknown"`
	// LongestCalm is the longest calm stretch in seconds.
	LongestCalm int `json:"longestCalm"`
	// FirstSound is how many seconds after the start the first dog sound came; -1 = none.
	FirstSound int `json:"firstSound"`
	// Settled is how many seconds after the start the dog came to rest; -1 = it did not, or nobody
	// can say.
	Settled int `json:"settled"`
	// Restless is set when the dog clearly never came to rest.
	Restless bool `json:"restless"`
	// Sounds covers all dog sounds together.
	Sounds Total            `json:"sounds"`
	Totals map[string]Total `json:"totals"`
	// Own are the states people made themselves, as far as they applied.
	Own []OwnTotal `json:"own"`
}

// OwnTotal is how often a state that people made applied.
type OwnTotal struct {
	Name string `json:"name"`
	Total
}

// Summarize computes the summary of the session from start to end.
func (r States) Summarize(start, end time.Time, episodes []Episode) Summary {
	s := Summary{Seconds: secs(end.Sub(start)), FirstSound: -1, Settled: -1, Totals: map[string]Total{}}
	byKind := map[string][]Span{}
	var gaps, sounds []Span
	for _, e := range episodes {
		span := e.at(start, end)
		if IsGap(e.Kind) {
			gaps = append(gaps, span)
			continue
		}
		byKind[e.Kind] = append(byKind[e.Kind], span)
		if sound.IsDog(e.Kind) {
			sounds = append(sounds, span)
			if after := secs(span.Start.Sub(start)); s.FirstSound < 0 || after < s.FirstSound {
				s.FirstSound = after
			}
		}
	}
	for kind, spans := range byKind {
		s.Totals[kind] = total(kind, spans)
	}
	s.Sounds = total("bark", sounds)
	s.Unknown = min(s.Seconds, length(merge(gaps)))
	calm := r.calmSpans(start, end, episodes, true)
	for _, c := range calm {
		s.LongestCalm = max(s.LongestCalm, secs(c.End.Sub(c.Start)))
	}
	s.Calm = min(s.Seconds, length(calm))
	if s.Seconds > 0 {
		s.Percent = int(math.Round(100 * float64(s.Calm) / float64(s.Seconds)))
		if len(calm) != 1 || !calm[0].Start.Equal(start) || !calm[0].End.Equal(end) {
			s.Percent = min(s.Percent, 99)
		}
	}
	for _, o := range r.Own {
		if x := o.spans(start, end, episodes); len(x) > 0 {
			s.Own = append(s.Own, OwnTotal{o.Name, Total{Seconds: length(x), Episodes: len(x)}})
		}
	}
	if after, ok := r.settle(start, end, episodes); ok {
		s.Settled = secs(after)
	} else {
		s.Restless = end.Sub(start) >= restlessAfter && s.Unknown*10 <= s.Seconds
	}
	return s
}

// total adds up one kind. Sounds with a short pause between them are one bout, like in the timeline.
func total(kind string, spans []Span) Total {
	merged := merge(spans)
	t := Total{Seconds: length(merged)}
	pause := time.Duration(0)
	if boutKey(kind) != "" {
		pause = boutGap
	}
	for i, s := range merged {
		if i == 0 || s.Start.Sub(merged[i-1].End) > pause {
			t.Episodes++
		}
	}
	return t
}

func merge(spans []Span) []Span {
	sort.Slice(spans, func(i, j int) bool { return spans[i].Start.Before(spans[j].Start) })
	var out []Span
	for _, s := range spans {
		if n := len(out); n > 0 && !s.Start.After(out[n-1].End) {
			out[n-1].End = later(out[n-1].End, s.End)
			continue
		}
		out = append(out, s)
	}
	return out
}

func length(spans []Span) int {
	var d time.Duration
	for _, s := range spans {
		d += s.End.Sub(s.Start)
	}
	return secs(d)
}

// Signal is the share of time with picture and sound in percent, and the missing seconds.
// Like the calm share, it only says 100 when nothing was missing.
func Signal(start, end time.Time, gaps []Span) (percent, missing int) {
	var inside []Span
	for _, g := range gaps {
		if g = (Span{later(g.Start, start), earlier(g.End, end)}); g.End.After(g.Start) {
			inside = append(inside, g)
		}
	}
	all := secs(end.Sub(start))
	missing = min(all, length(merge(inside)))
	if missing == 0 {
		return 100, 0
	}
	return min(99, int(math.Round(100*float64(all-missing)/float64(all)))), missing
}

func secs(d time.Duration) int { return int(d.Round(time.Second) / time.Second) }

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func earlier(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}
