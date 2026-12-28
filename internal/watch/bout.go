package watch

import (
	"cmp"
	"maps"
	"slices"
	"strconv"
	"time"

	"github.com/tyesty/doggofon/internal/sound"
	"github.com/tyesty/doggofon/internal/store"
)

// boutGap is the longest pause within one bout. One camera already treats sounds that close
// together as one episode, so several cameras do the same.
var boutGap = DefaultTuning().SoundGap

// A camera that comes and goes is one entry, not one for every time it does. gapPause is how long it
// may work in between, and cameras that fail and return within gapSpread of each other had the same
// reason, such as a restart of Doggofon.
const (
	gapPause  = 2 * time.Minute
	gapSpread = 30 * time.Second
)

// minorShare is the share of the hits below which a kind of sound is not worth its name in a bout:
// in a minute of barking a single window always sounds like something else.
const minorShare = 0.1

// Bout is what people see as one event: the same sounds, no matter how many cameras heard them.
// The embedded event covers all of it and points to the camera that shows it best.
type Bout struct {
	store.Event
	// Kinds are the sounds in it, the most frequent first.
	Kinds []string
	// Views is the best recording of each camera, the best of all first.
	Views []store.Event
	// Parts are the episodes it is made of.
	Parts []store.Event
}

// boutKey says which events belong together when they happen at the same time. Movement stays with
// its camera, because each one sees something else.
func boutKey(kind string) string {
	g, ok := sound.Find(kind)
	switch {
	case !ok:
		return ""
	case g.Dog:
		return "dog"
	}
	return g.ID
}

// Bouts joins the events of any number of sessions, each session in order of time.
func Bouts(events []store.Event) []Bout {
	events = slices.Clone(events)
	slices.SortStableFunc(events, func(a, b store.Event) int {
		return cmp.Or(cmp.Compare(a.SessionID, b.SessionID), a.Start.Compare(b.Start), cmp.Compare(a.ID, b.ID))
	})
	type key struct {
		session int64
		sound   string
	}
	var groups []*group
	open := map[key]*group{}
	for _, e := range events {
		if IsGap(e.Kind) {
			continue
		}
		k := key{e.SessionID, boutKey(e.Kind)}
		if g := open[k]; g != nil && k.sound != "" && e.Start.Sub(g.end) <= boutGap {
			g.parts, g.end = append(g.parts, e), later(g.end, e.End)
			continue
		}
		g := &group{[]store.Event{e}, e.End}
		groups, open[k] = append(groups, g), g
	}
	groups = append(groups, gapGroups(events)...)
	slices.SortStableFunc(groups, func(a, b *group) int {
		x, y := a.parts[0], b.parts[0]
		return cmp.Or(cmp.Compare(x.SessionID, y.SessionID), x.Start.Compare(y.Start), cmp.Compare(x.ID, y.ID))
	})
	out := make([]Bout, len(groups))
	for i, g := range groups {
		out[i] = join(g.parts, g.end, events)
	}
	return out
}

type group struct {
	parts []store.Event
	end   time.Time
}

// gapGroups joins the gaps among sorted events, first those of each camera, then those of cameras
// that were gone at the same time.
func gapGroups(events []store.Event) []*group {
	var single, out []*group
	open := map[[2]string]*group{}
	for _, e := range events {
		if !IsGap(e.Kind) {
			continue
		}
		k := [2]string{strconv.FormatInt(e.SessionID, 10), e.CameraID}
		if g := open[k]; g != nil && e.Start.Sub(g.end) <= gapPause {
			g.parts, g.end = append(g.parts, e), later(g.end, e.End)
			continue
		}
		g := &group{[]store.Event{e}, e.End}
		single, open[k] = append(single, g), g
	}
	for _, g := range single {
		i := slices.IndexFunc(out, func(o *group) bool {
			a, b := o.parts[0], g.parts[0]
			return a.SessionID == b.SessionID && b.Start.Sub(a.Start).Abs() <= gapSpread && g.end.Sub(o.end).Abs() <= gapSpread
		})
		if i < 0 {
			out = append(out, g)
			continue
		}
		out[i].parts, out[i].end = append(out[i].parts, g.parts...), later(out[i].end, g.end)
	}
	return out
}

func join(parts []store.Event, end time.Time, all []store.Event) Bout {
	first := parts[0]
	b := Bout{Event: first, Kinds: kindsOf(parts), Views: viewsOf(parts, end, all), Parts: parts}
	best := b.Views[0]
	b.ID, b.CameraID, b.Clip, b.Kind = best.ID, best.CameraID, best.Clip, b.Kinds[0]
	b.End, b.Hits, b.Labels, b.Before = end, 0, nil, nil
	for _, p := range parts {
		b.Hits += p.Hits
		b.Peak = max(b.Peak, p.Peak)
		b.Dog = b.Dog || p.Dog
		for _, l := range p.Labels {
			if !slices.Contains(b.Labels, l) {
				b.Labels = append(b.Labels, l)
			}
		}
		if p.Start.Sub(first.Start) > boutGap {
			continue // what was noticed during the bout did not set it off
		}
		for _, c := range p.Before {
			if !slices.ContainsFunc(b.Before, func(o store.Cue) bool { return o.Kind == c.Kind }) {
				b.Before = append(b.Before, c)
			}
		}
	}
	return b
}

func kindsOf(parts []store.Event) []string {
	if IsGap(parts[0].Kind) {
		var kinds []string
		for _, k := range []string{KindNoPicture, KindNoSound} {
			if slices.ContainsFunc(parts, func(p store.Event) bool { return p.Kind == k }) {
				kinds = append(kinds, k)
			}
		}
		return kinds
	}
	hits, all := map[string]int{}, 0
	var kinds []string
	for _, p := range parts {
		if !slices.Contains(kinds, p.Kind) {
			kinds = append(kinds, p.Kind)
		}
		hits[p.Kind] += p.Hits
		all += p.Hits
	}
	slices.SortStableFunc(kinds, func(a, b string) int { return cmp.Compare(hits[b], hits[a]) })
	return slices.DeleteFunc(kinds, func(k string) bool {
		g, _ := sound.Find(k)
		return k != kinds[0] && (g.Fallback || float64(hits[k]) < minorShare*float64(all))
	})
}

// viewsOf picks the longest recording of each camera. A camera that shows the dog comes first, then
// the one that heard it loudest and was therefore probably closest.
func viewsOf(parts []store.Event, end time.Time, all []store.Event) []store.Event {
	var views []store.Event
	for _, p := range parts {
		i := slices.IndexFunc(views, func(v store.Event) bool { return v.CameraID == p.CameraID })
		if i < 0 {
			views = append(views, p)
			continue
		}
		v := views[i]
		if p.Clip != v.Clip && p.Clip || p.Clip == v.Clip && p.End.Sub(p.Start) > v.End.Sub(v.Start) {
			views[i] = p
		}
	}
	if len(views) == 1 {
		return views
	}
	seen := map[string]int{}
	for _, p := range parts {
		seen[p.CameraID] += p.Seen
	}
	if !slices.ContainsFunc(views, func(v store.Event) bool { return seen[v.CameraID] > 0 }) {
		guess(seen, parts[0], end, all)
	}
	slices.SortStableFunc(views, func(a, b store.Event) int {
		if a.Clip != b.Clip {
			if a.Clip {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(seen[b.CameraID], seen[a.CameraID]), cmp.Compare(b.Peak, a.Peak))
	})
	return views
}

// guess marks where the dog probably is when no camera saw it at that time: where it moves, else
// where something moved last. That may well be a dog that was not recognised; what somebody else
// did has a kind of its own.
func guess(seen map[string]int, first store.Event, end time.Time, all []store.Event) {
	var last store.Event
	moves := map[string]int{}
	for _, e := range all {
		if e.SessionID != first.SessionID || e.Kind != KindMoving || e.Start.After(end) {
			continue
		}
		if !e.End.Before(first.Start) {
			moves[e.CameraID] = max(moves[e.CameraID], 1)
			if e.Dog {
				moves[e.CameraID] = 2
			}
		}
		if e.End.After(last.End) {
			last = e
		}
	}
	if len(moves) == 0 {
		moves[last.CameraID] = 1
	}
	maps.Copy(seen, moves)
}
