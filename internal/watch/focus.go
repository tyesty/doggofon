package watch

import "time"

const (
	// focusSure is how long another camera must be the more interesting one before the picture
	// changes, focusStay how long a picture stays at least.
	focusSure = time.Second
	focusStay = 6 * time.Second
	// inView is how long the dog counts as being in the picture for this. A resting dog is looked
	// for every ten seconds.
	inView = 25 * time.Second
)

// focus is the camera on which something is happening. It is decided here, so that every display
// shows the same one.
type focus struct {
	camera string
	since  time.Time
	// next has been more interesting since nextAt.
	next   string
	nextAt time.Time
}

// interest says how much there is to see on a camera; 0 is no picture.
func (t *Tracker) interest(now time.Time) int {
	s := t.Status(now)
	switch {
	case !s.Picture:
		return 0
	case s.Activity == ActivityMoving:
		return 5
	case s.Dog && now.Sub(t.dogAt) <= inView:
		return 4
	case t.open[KindMoving] != nil:
		return 3
	case s.Dog || s.Heard != "" || t.open[KindStir] != nil: // somebody else moves, or comes home
		return 2
	}
	return 1
}

// choose keeps the camera unless another one is clearly more interesting for a moment. order
// decides between equals.
func (f *focus) choose(now time.Time, order []string, interest func(id string) int) {
	best, most := "", 0
	for _, id := range order {
		if n := interest(id); n > most {
			best, most = id, n
		}
	}
	current := 0
	if f.camera != "" {
		current = interest(f.camera)
	}
	switch {
	case most <= current: // also when there is no picture at all
		f.next = ""
		return
	case current == 0: // nothing to see here, so there is no reason to wait
	case best != f.next:
		f.next, f.nextAt = best, now
		return
	case now.Sub(f.nextAt) < focusSure || now.Sub(f.since) < focusStay:
		return
	}
	f.camera, f.since, f.next = best, now, ""
}
