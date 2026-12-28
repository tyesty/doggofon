package watch

import (
	"slices"
	"time"

	"github.com/tyesty/doggofon/internal/motion"
	"github.com/tyesty/doggofon/internal/store"
	"github.com/tyesty/doggofon/internal/vision"
)

const (
	// cueWithin is how long before a sound of the dog something may have set it off.
	cueWithin = time.Minute
	// cueMemory is how far back Doggofon looks to tell a cue from what is there all the time.
	cueMemory = 10 * time.Minute
	// cueCommon earlier minutes with the same noise make it background, like a radio.
	cueCommon = 3
)

// cues remembers the noises of the last minutes in all rooms, also those nobody wants to be told
// about. It is only kept in memory; what stays is what came before a sound of the dog.
type cues []cue

type cue struct {
	kind string
	at   time.Time
}

func (c *cues) add(kind string, now time.Time) {
	*c = slices.DeleteFunc(*c, func(v cue) bool { return now.Sub(v.at) > cueMemory })
	*c = append(*c, cue{kind, now})
}

// before lists what came shortly before the given time, the latest first.
func (c cues) before(start time.Time) []store.Cue {
	var out []store.Cue
	minutes := map[string]map[int]bool{}
	for i := len(c) - 1; i >= 0; i-- {
		v, ago := c[i], start.Sub(c[i].at)
		switch {
		case ago < 0:
		case ago <= cueWithin:
			if !slices.ContainsFunc(out, func(o store.Cue) bool { return o.Kind == v.kind }) {
				out = append(out, store.Cue{Kind: v.kind, Seconds: secs(ago)})
			}
		default:
			if minutes[v.kind] == nil {
				minutes[v.kind] = map[int]bool{}
			}
			minutes[v.kind][int(ago/time.Minute)] = true
		}
	}
	return slices.DeleteFunc(out, func(o store.Cue) bool { return len(minutes[o.Kind]) >= cueCommon })
}

func addHeat(sum, more []uint16) []uint16 {
	if sum == nil {
		return more
	}
	for i, v := range more {
		sum[i] += v
	}
	return sum
}

const (
	// lairFor is how long a place counts as taken after an animal was last seen there.
	lairFor = 30 * time.Second
	// astrayEnough pictures in a row must show the dog away from its place: a hand in front of
	// it changes the outline for a moment.
	astrayEnough = 2
	// settledAfter pictures in one place make it one where the animal lies, not one it passed.
	settledAfter = 5
)

// lair remembers where animals lie. A soft toy looks like a dog, but it never leaves its place.
type lair struct {
	spots  []spot
	astray int
}

type spot struct {
	vision.Box
	seen time.Time
	hits int
}

// look takes the dogs of one picture. It tells whether one has moved to another place, and
// whether all of them lie where they were.
func (l *lair) look(now time.Time, dogs []vision.Box) (moved, still bool) {
	l.spots = slices.DeleteFunc(l.spots, func(s spot) bool {
		return now.Sub(s.seen) > lairFor || s.hits < settledAfter && !slices.ContainsFunc(dogs, s.Same)
	})
	first := len(l.spots) == 0
	var away []vision.Box
	for _, d := range dogs {
		if i := slices.IndexFunc(l.spots, func(s spot) bool { return s.Same(d) }); i >= 0 {
			l.spots[i].seen = now // the box stays, so that creeping away adds up
			l.spots[i].hits++
		} else {
			away = append(away, d)
		}
	}
	if len(away) == 0 {
		l.astray = 0
		return false, len(dogs) > 0
	}
	if !first {
		if l.astray++; l.astray < astrayEnough {
			return false, false
		}
	}
	hits := 1
	if first {
		hits = settledAfter // it was there already
	}
	for _, d := range away {
		l.spots = append(l.spots, spot{d, now, hits})
	}
	return !first, false
}

// turnShare of the changes must lie on the dog for it to turn over. Whatever moves in front of it
// also changes the picture around it.
const turnShare = 0.8

// mover decides who moved: heat tells where the picture changed, seen who is in it, moved and
// still what the lair says about the dogs. In doubt it is unclear: calling the dog somebody else
// would hide that it is restless, and calling a hand the dog would make the records worthless.
func mover(heat []uint16, seen vision.Seen, moved, still bool) Mover {
	if heat == nil {
		return MoverUnclear
	}
	if moved {
		return MoverDog
	}
	in := func(boxes []vision.Box) func(x, y float64) bool {
		grown := make([]vision.Box, len(boxes))
		for i, b := range boxes {
			grown[i] = b.Grow(0.2) // it has moved on since
		}
		return func(x, y float64) bool {
			return slices.ContainsFunc(grown, func(b vision.Box) bool { return b.Has(x, y) })
		}
	}
	dog, person := in(seen.Dogs), in(seen.People)
	var all, dogs, people float64
	for i, v := range heat {
		if v == 0 {
			continue
		}
		x, y := (float64(i%motion.Width)+0.5)/motion.Width, (float64(i/motion.Width)+0.5)/motion.Height
		all += float64(v)
		if dog(x, y) {
			dogs += float64(v)
		} else if person(x, y) {
			people += float64(v)
		}
	}
	switch {
	case all == 0:
		return MoverUnclear
	case still && len(seen.People) == 0 && dogs/all >= turnShare:
		return MoverTurn
	case dogs/all >= 0.25:
		return MoverUnclear // it may get up, or something moves in front of it
	case still, len(seen.Dogs) == 0 && people/all >= 0.5:
		return MoverOther
	}
	return MoverUnclear
}
