package watch

import "time"

const (
	// calmFor is how long it has to stay calm before the dog counts as settled: the same time
	// after which Doggofon says that it is probably asleep.
	calmFor = asleepAfter
	// turningOver is a movement so short that also a sleeping dog makes it.
	turningOver = 10 * time.Second
	// restlessAfter is how long a session must last before "never settled" means anything.
	restlessAfter = 2 * calmFor
)

// settle finds out how long the dog took to settle: the start of the first long stretch that is calm
// all the time.
func (s States) settle(start, end time.Time, episodes []Episode) (after time.Duration, ok bool) {
	for _, x := range s.calmSpans(start, end, episodes, false) {
		if x.End.Sub(x.Start) >= calmFor {
			return x.Start.Sub(start), true
		}
	}
	return 0, false
}
