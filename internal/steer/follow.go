package steer

import (
	"fmt"
	"math"
	"time"

	"github.com/tyesty/doggofon/internal/camera"
	"github.com/tyesty/doggofon/internal/vision"
)

const (
	// The dog may be this far from the middle before the camera turns, in shares of the picture.
	// A motor that hums at every step would only make it restless.
	roomX, roomY = 0.2, 0.22
	// Once it turns, it is told again when it would miss the dog by adjust, and stopped when less
	// than enough is left.
	adjust, enough = 0.08, 0.05
	// awakeFor is how long after a movement the dog is still followed. One that lies still is
	// left alone, and so is a soft toy, which looks like a dog but never moves. During a turn a
	// dog moves when it gets strolled away from where it was, more than a measured turn is off.
	awakeFor = 10 * time.Second
	strolled = 0.1

	// slow and fast are the speeds of the camera; farAway is what needs the fast one.
	slow, fast       = 0.5, 1.0
	farAway          = 0.25
	stepMin, stepMax = 300 * time.Millisecond, 3 * time.Second
	// startup is how much of a turn the motor needs to get going.
	startup = 200 * time.Millisecond
	// How much of the picture passes in a second is measured whenever the camera turns evenly,
	// which it does after settled. It starts with rates, what a Tapo C230 does.
	rateMin, rateMax = 0.08, 5.0
	settled          = 300 * time.Millisecond
	// lagFirstSeen is how late a turn shows in the picture before that was measured.
	lagFirstSeen         = time.Second
	lagLeast, lagLongest = 100 * time.Millisecond, 4 * time.Second
	// moves is the least movement of the picture from one frame to the next that is a turn.
	moves = 0.015
	// A camera that should turn but does not for stuckFor did not obey or is at its end. It is
	// told again, and after stuckMax times Doggofon does not try to go further there for endFor.
	stuckFor = 800 * time.Millisecond
	stuckMax = 2
	endFor   = 30 * time.Second

	// soon is how far ahead the dog is about to leave the middle, ahead how far before a walking
	// dog Doggofon aims. aheadMax keeps a dog that stops meanwhile in the picture.
	soon, ahead = 700 * time.Millisecond, 700 * time.Millisecond
	aheadMax    = 0.3
	// The pace is taken over paceOver and believed for paceFor.
	// Below brisk a short look is not enough, because the boxes tremble.
	paceOver, paceFor = 700 * time.Millisecond, 4 * time.Second
	brisk             = 0.2
	// edge is where a box counts as cut off, cutOff how far out the dog then is at least. One that
	// nearly fills the picture is less far out: ofFree is the share of the free space on the other
	// side that it may take, so little that the camera does not turn back right after.
	edge, cutOff = 0.03, 0.28
	ofFree       = 0.8

	// A dog that was out of sight for newAfter is watched for watchFor before the camera turns:
	// at the edge it may be coming in as well as going out.
	newAfter, watchFor = 3 * time.Second, 230 * time.Millisecond
	// For trust after the dog was recognised, a movement may be the dog. The longer ago, the
	// farther it may have come.
	trust          = 5 * time.Second
	near, nearGrow = 0.4, 0.25

	// When the dog walks out of the picture, Doggofon turns after it without a stop, by sweepX or
	// sweepY of the picture, waits there for sweepWait and turns back. missFor is how long the dog
	// must be out of sight, because the model misses it now and then.
	sweepX, sweepY = 1.6, 0.6
	sweepWait      = 2 * time.Second
	missFor        = 600 * time.Millisecond

	// lostAfter is how long the dog is out of sight before Doggofon looks for it.
	lostAfter = 30 * time.Second
	// lookFor is how long it looks at each stored place, tourAgain the pause between two rounds.
	lookFor   = 8 * time.Second
	tourAgain = 10 * time.Minute
)

// Step is one thing the camera should do: turn for a while, stop or go to a stored place.
type Step struct {
	Pan, Tilt float64
	For       time.Duration
	Stop      bool
	Place     string
}

// Dog is a dog in the picture.
type Dog struct {
	vision.Box
	// Moving is set when the picture changes there.
	Moving bool
	// Guess is set when only the movement was seen, not the dog.
	Guess bool
}

type vec [2]float64 // to the right and down, in shares of the picture

func (a vec) plus(b vec) vec  { return vec{a[0] + b[0], a[1] + b[1]} }
func (a vec) minus(b vec) vec { return vec{a[0] - b[0], a[1] - b[1]} }
func (a vec) longest() float64 {
	return max(math.Abs(a[0]), math.Abs(a[1]))
}

// Follower decides how a camera follows the dog. It only thinks; the caller turns the camera.
//
// It knows from every frame where the camera looks, so it finds the dog in the room and not only
// in the picture, also while the camera turns. What it sees is always a little old. So it adds
// what the camera was told since then, and only corrects that.
type Follower struct {
	views []view // the last frames
	pose  vec    // where the camera looks, from where it began

	orders []order
	// waiting is when the camera should have begun to turn, until that shows in the picture. The
	// orders may change meanwhile.
	waiting time.Time
	rate    [2][2]float64 // on each axis at each speed
	known   [2][2]bool    // whether that was measured
	gear    int           // of the last order
	told    [2][2]float64 // how far the camera should have turned lately, and how far it did
	moved   [2][2]float64
	lag     time.Duration
	timed   bool // whether the lag was measured
	idle    time.Duration
	stuck   int
	ends    map[end]time.Time

	seen, awake time.Time
	sure        time.Time // when it was really recognised
	off         vec       // where it was, from the middle
	at          vec       // where it was in the room
	gone        bool      // it was last seen on its way out
	out         vec       // in this direction

	newAt  time.Time // when it came into sight
	from   []sight   // for the pace
	pace   vec       // shares of the picture in a second
	paceAt time.Time

	sweep   sweep
	home    vec // where the camera looked when the dog walked out
	arrived time.Time

	route  []string  // the places still to look at; nil without a round
	tourAt time.Time // when the current place was reached or the next round may start
}

type view struct {
	n    int
	at   time.Time
	pose vec
}

// sight is where the middle of the dog was in the room, not guessed from a cut-off part.
type sight struct {
	at  time.Time
	mid vec
}

type end struct {
	axis int
	plus bool
}

// order is a turn the camera was told to make.
type order struct {
	from, until time.Time
	v           vec
}

type sweep int

const (
	still sweep = iota
	after
	back
	over
)

var (
	speeds = [2]float64{slow, fast}
	rates  = [2][2]float64{{0.27, 0.45}, {0.55, 0.95}}
)

// NewFollower starts without having seen the dog.
func NewFollower() *Follower {
	return &Follower{rate: rates, lag: lagFirstSeen, ends: map[end]time.Time{}}
}

// Fresh starts again, but keeps what was learned about the camera.
func (f *Follower) Fresh() *Follower {
	n := NewFollower()
	n.rate, n.known, n.lag, n.timed = f.rate, f.known, f.lag, f.timed
	n.views, n.pose = f.views, f.pose
	return n
}

func gearOf(v float64) int {
	if math.Abs(v) > slow {
		return 1
	}
	return 0
}

// speed is how much of the picture passes in a second at this speed of the motor.
func (f *Follower) speed(axis int, v float64) float64 {
	g := gearOf(v)
	return f.rate[axis][g] * v / speeds[g]
}

// planned is how far the orders turn the camera after this moment of its own time.
func (f *Follower) planned(from time.Time) (way vec) {
	for _, o := range f.orders {
		begin := o.from
		if from.After(begin) && f.waiting.IsZero() {
			begin = from
		}
		if d := o.until.Sub(begin).Seconds(); d > 0 {
			for i, v := range o.v {
				way[i] += f.speed(i, v) * d
			}
		}
	}
	return way
}

// Frame takes how far the picture moved since the frame before. Frames are counted, so that Look
// can name the one it means. If it is not ok, the picture did not tell.
func (f *Follower) Frame(n int, now time.Time, x, y float64, ok bool) {
	last := now
	if len(f.views) > 0 {
		last = f.views[len(f.views)-1].at
	}
	d := now.Sub(last)
	shows := now.Add(-f.lag) // the camera's time in this frame
	moved := vec{x, y}
	told := f.planned(shows.Add(-d)).minus(f.planned(shows))
	if !ok {
		moved = told
	} else if d > 0 && d < time.Second {
		waited := !f.waiting.IsZero()
		if f.learn(now, d, moved); !waited {
			f.learnRates(told, moved)
		}
	}
	f.pose = f.pose.plus(moved)
	f.views = append(f.views, view{n, now, f.pose})
	if len(f.views) > 24 {
		f.views = f.views[1:]
	}
	for len(f.orders) > 0 && f.waiting.IsZero() && shows.After(f.orders[0].until) {
		f.orders = f.orders[1:]
	}
}

// learn compares the picture with the orders: how late they show, how fast the camera turns, and
// whether it turns at all.
func (f *Follower) learn(now time.Time, d time.Duration, moved vec) {
	if len(f.orders) == 0 {
		return
	}
	o := f.orders[0]
	axis := 0
	if math.Abs(f.speed(1, o.v[1])) > math.Abs(f.speed(0, o.v[0])) {
		axis = 1
	}
	if !f.waiting.IsZero() {
		if late := now.Sub(f.waiting); moved.longest() >= moves {
			late = min(max(late, lagLeast), lagLongest)
			if f.timed {
				late = (f.lag + late) / 2
			}
			f.lag, f.timed, f.waiting, f.idle, f.stuck = late, true, time.Time{}, 0, 0
		} else if late > f.lag+stuckFor {
			f.refused(now, axis, o.v[axis] > 0)
		}
		return
	}
	turns := moved[axis]*o.v[axis] > 0 && math.Abs(moved[axis]) >= moves
	shows := now.Add(-f.lag)
	if shows.Add(-d-settled).Before(o.from) || shows.Add(settled/2).After(o.until) {
		f.idle = 0
		return
	}
	if !turns {
		if f.idle += d; f.idle >= stuckFor {
			f.refused(now, axis, o.v[axis] > 0)
		}
		return
	}
	f.idle, f.stuck = 0, 0
}

// learnRates compares how far the camera should have turned with how far it did. One frame is not
// exact, because the lag trembles, so the last ones count together.
func (f *Follower) learnRates(told, moved vec) {
	const fades, sure, atOnce = 0.85, 0.12, 0.25
	for i := range told {
		if math.Abs(told[i]) < 0.005 && math.Abs(moved[i]) < 0.005 {
			continue
		}
		g := f.gear
		t, m := &f.told[i][g], &f.moved[i][g]
		*t, *m = *t*fades+math.Abs(told[i]), *m*fades+math.Abs(moved[i])
		if *t < sure {
			continue
		}
		by := min(max(*m / *t, 1.0/3), 3)
		if f.known[i][g] {
			by = 1 + (by-1)*atOnce
		}
		at := &f.rate[i][g]
		was := *at
		*at = min(max(was*by, rateMin), rateMax)
		*t *= *at / was
		if f.known[i][g] = true; !f.known[i][1-g] {
			// The other speed is probably as far off.
			o := &f.rate[i][1-g]
			*o = min(max(*o**at/was, rateMin), rateMax)
		}
	}
}

// refused forgets the orders, because the camera does not turn.
func (f *Follower) refused(now time.Time, axis int, plus bool) {
	f.orders, f.waiting, f.idle = nil, time.Time{}, 0
	if f.stuck++; f.stuck >= stuckMax {
		f.stuck = 0
		f.ends[end{axis, plus}] = now.Add(endFor)
	}
}

// String tells for the log where the camera looks and what was learned about it.
func (f *Follower) String() string {
	return fmt.Sprintf("looks at %.2f %.2f, rates %.2f, lag %.2f s", f.pose[0], f.pose[1], f.rate, f.lag.Seconds())
}

// Near tells whether something at this point may be the dog, by where it was a moment ago. Half
// a dog at the edge is not recognised, but the picture still changes there.
func (f *Follower) Near(now time.Time, x, y float64) bool {
	ago := now.Sub(f.sure)
	if ago > trust || f.route != nil {
		return false
	}
	at := f.where(now).minus(f.pose)
	return math.Hypot(x-0.5-at[0], y-0.5-at[1]) < near+nearGrow*ago.Seconds()
}

// where is the place in the room the dog should have reached by now.
func (f *Follower) where(now time.Time) vec {
	at := f.at
	if now.Sub(f.paceAt) <= paceFor {
		for i := range at {
			at[i] += min(max(f.pace[i]*now.Sub(f.seen).Seconds(), -0.5), 0.5)
		}
	}
	return at
}

// Look takes the dogs in the picture of the given frame and tells what to do. The camera may be
// turned when it is free; ready is not set while it still takes an order.
func (f *Follower) Look(n int, now time.Time, dogs []Dog, free, ready bool) (Step, bool) {
	at, pose := now, f.pose
	for _, v := range f.views {
		if v.n == n && now.Sub(v.at) < 5*time.Second {
			at, pose = v.at, v.pose
		}
	}
	if !free {
		f.orders, f.waiting, f.sweep = nil, time.Time{}, over // somebody else turns it
	}
	d, ok := f.pick(at, pose, dogs)
	if !ok {
		if !free || !ready {
			return Step{}, false
		}
		return f.search(now)
	}
	f.route, f.tourAt, f.sweep = nil, time.Time{}, still
	appeared := at.Sub(f.seen) > newAfter
	f.seen, f.home = at, pose
	if !d.Guess {
		f.sure = at
	}
	f.off = offset(d.Box)
	f.at = pose.plus(f.off)
	mid := pose.plus(vec{(d.X0+d.X1)/2 - 0.5, (d.Y0+d.Y1)/2 - 0.5})
	if appeared {
		f.from, f.pace, f.newAt = nil, vec{}, at
	}
	if d.Moving || len(f.from) > 0 && mid.minus(f.from[0].mid).longest() > strolled {
		f.awake = at
	}
	f.measure(at, mid)

	// Where it is about to be, compared with where it may be.
	room := vec{roomX, roomY}
	var next, later vec
	by := 0.0
	for i := range next {
		next[i] = f.off[i] + f.pace[i]*soon.Seconds()
		if next[i]*f.off[i] < 0 {
			next[i] = 0 // it is coming back by itself
		}
		by = max(by, math.Abs(next[i])/room[i])
		later[i] = f.off[i] + f.pace[i]*2
	}
	f.leaves(later, by > 1.6 || later.longest() > 0.45)
	if !free || !ready || now.Sub(f.newAt) < watchFor {
		return Step{}, false
	}

	unseen := f.planned(at.Add(-f.lag))
	rest := f.planned(now)
	turning := unseen.longest() > 0.02
	if !turning && (by <= 1 || at.Sub(f.awake) > awakeFor) {
		return Step{}, false
	}
	var way vec
	for i := range way {
		lead := now.Sub(at).Seconds() + ahead.Seconds()
		way[i] = f.off[i] + min(max(f.pace[i]*lead, -aheadMax), aheadMax)
		if !turning && (way[i]*f.off[i] < 0 || math.Abs(way[i]) < room[i]/2) {
			way[i] = 0
		}
	}
	miss := way.minus(unseen)
	if turning && miss.longest() < adjust {
		return Step{}, false
	}
	s, ok := f.turn(now, miss.plus(rest), rest)
	if ok && !s.Stop {
		// If it is not there after the turn, it went on in the same direction.
		f.leaves(way, true)
	}
	return s, ok
}

// leaves remembers whether the dog is on its way out, and where to.
func (f *Follower) leaves(way vec, gone bool) {
	if f.gone = gone; !gone {
		return
	}
	side := 0
	if math.Abs(way[1]) > math.Abs(way[0]) {
		side = 1
	}
	f.out = vec{}
	f.out[side] = math.Copysign(1, way[side])
}

// turn makes an order out of the way from here, on both axes at once. rest is what the camera
// still does by itself.
func (f *Follower) turn(now time.Time, way, rest vec) (Step, bool) {
	for i := range way {
		if now.Before(f.ends[end{i, way[i] > 0}]) || math.Abs(way[i]) < enough/2 {
			way[i] = 0
		}
	}
	if way.longest() < enough {
		if rest.longest() < enough {
			return Step{}, false
		}
		f.halt(now)
		return Step{Stop: true}, true
	}
	g := 0
	if way.longest() > farAway || math.Abs(f.pace[0]) > f.rate[0][0]*0.7 {
		g = 1
	}
	// The axis that takes longest gets the full speed.
	long := max(math.Abs(way[0])/f.rate[0][g], math.Abs(way[1])/f.rate[1][g])
	// What would be over at once goes slower instead, so that it does not go too far.
	full := speeds[g] * min(max(long/stepMin.Seconds(), 0.3), 1)
	long *= speeds[g] / full
	f.gear = g
	var v vec
	for i := range way {
		if way[i] != 0 {
			v[i] = math.Copysign(speeds[g]*math.Abs(way[i])/f.rate[i][g]/long, way[i])
		}
	}
	took := time.Duration(long * float64(time.Second))
	begin := now
	starts := rest.longest() < 0.01 || rest[0]*way[0]+rest[1]*way[1] < 0
	if starts {
		took += startup
		begin = now.Add(startup)
	}
	took = min(max(took, stepMin), stepMax)
	waiting := f.waiting
	if f.halt(now); len(f.orders) == 0 {
		// The camera may have begun already, although nothing shows.
		if f.waiting = waiting; waiting.IsZero() {
			f.waiting = begin
		}
	}
	f.orders = append(f.orders, order{from: begin, until: now.Add(took), v: v})
	return Step{Pan: v[0], Tilt: -v[1], For: took}, true // down in the picture is down in the room
}

// halt ends the orders now.
func (f *Follower) halt(now time.Time) {
	kept := f.orders[:0]
	for _, o := range f.orders {
		if o.until.After(now) {
			o.until = now
		}
		if o.until.After(o.from) {
			kept = append(kept, o)
		}
	}
	if f.orders = kept; len(kept) == 0 {
		f.waiting = time.Time{}
	}
}

// measure takes the pace of the dog.
func (f *Follower) measure(now time.Time, mid vec) {
	f.from = append(f.from, sight{now, mid})
	for len(f.from) > 2 && now.Sub(f.from[1].at) >= paceOver {
		f.from = f.from[1:]
	}
	// The whole time is steadier, but a dog that has just set off is quicker than that.
	for n, s := range f.from {
		d := now.Sub(s.at)
		if d < paceOver/3 {
			break
		}
		for i := range f.pace {
			if v := (mid[i] - s.mid[i]) / d.Seconds(); n == 0 || math.Abs(v) > max(brisk, math.Abs(f.pace[i])) {
				f.pace[i] = v
			}
		}
		f.paceAt = now
	}
	if now.Sub(f.paceAt) > paceFor {
		f.pace = vec{}
	}
}

// search turns after a dog that has just walked out, and back if it is not there.
func (f *Follower) search(now time.Time) (Step, bool) {
	if f.route != nil || !f.gone || now.Sub(f.seen) < missFor || f.sweep == over {
		return Step{}, false
	}
	if f.sweep == still {
		if f.seen.Sub(f.awake) > awakeFor {
			return Step{}, false
		}
		f.sweep, f.arrived = after, time.Time{}
	}
	to := f.home
	if f.sweep == after {
		to = to.plus(vec{f.out[0] * sweepX, f.out[1] * sweepY})
	}
	at := now
	if len(f.views) > 0 {
		at = f.views[len(f.views)-1].at
	}
	rest := f.planned(now)
	way := to.minus(f.pose).minus(f.planned(at.Add(-f.lag))).plus(rest)
	if way.longest() > 2*enough && rest.longest() > 0.15 && way[0]*rest[0]+way[1]*rest[1] > 0 {
		return Step{}, false // on its way
	}
	if way.longest() > 2*enough {
		if s, ok := f.turn(now, way, rest); ok && !s.Stop {
			return s, true
		}
	}
	// It is there, or cannot go on.
	if f.sweep == back {
		f.sweep = over
		return Step{}, false
	}
	if f.arrived.IsZero() {
		f.arrived = now
	}
	if now.Sub(f.arrived) >= sweepWait {
		f.sweep = back
	}
	return Step{}, false
}

// pick prefers a dog that moves, and then the one that is where the dog should be.
func (f *Follower) pick(now time.Time, pose vec, dogs []Dog) (best Dog, ok bool) {
	least, at := math.Inf(1), f.where(now).minus(pose)
	for _, d := range dogs {
		o := offset(d.Box)
		far := math.Hypot(o[0]-at[0], o[1]-at[1])
		if !d.Moving {
			far += 2
		}
		if far < least {
			best, least, ok = d, far, true
		}
	}
	return best, ok
}

// offset is how far a dog is from the middle. One that is cut off at an edge is farther out than
// what can be seen of it.
func offset(b vision.Box) vec {
	o := vec{(b.X0+b.X1)/2 - 0.5, (b.Y0+b.Y1)/2 - 0.5}
	for i, side := range [2][2]float64{{b.X0, b.X1}, {b.Y0, b.Y1}} {
		low, high := side[0] < edge, side[1] > 1-edge
		if low && !high {
			o[i] = min(o[i], -min(cutOff, ofFree*(1-side[1])))
		}
		if high && !low {
			o[i] = max(o[i], min(cutOff, ofFree*side[0]))
		}
	}
	return o
}

// Lost tells whether Doggofon should look for the dog at the stored places. It must have left the
// picture: one that vanished in the middle of it is probably asleep there, curled up so that it
// is not recognised.
func (f *Follower) Lost(now time.Time) bool {
	return f.route == nil && f.gone && now.Sub(f.seen) > lostAfter && !now.Before(f.tourAt)
}

// Search starts a round through the places that ends at the first one.
func (f *Follower) Search(now time.Time, places []camera.Preset) (Step, bool) {
	if len(places) == 0 {
		f.tourAt = now.Add(tourAgain)
		return Step{}, false
	}
	f.route, f.orders, f.waiting = []string{}, nil, time.Time{}
	for _, p := range places {
		f.route = append(f.route, p.ID)
	}
	if len(places) > 1 {
		f.route = append(f.route, places[0].ID)
	}
	return f.next(now)
}

// Tick goes on with a round. Call it once a second while the picture is clear.
func (f *Follower) Tick(now time.Time) (Step, bool) {
	if f.route == nil {
		return Step{}, false
	}
	if f.tourAt.IsZero() {
		f.tourAt = now // it has just arrived
	}
	if now.Sub(f.tourAt) < lookFor {
		return Step{}, false
	}
	return f.next(now)
}

func (f *Follower) next(now time.Time) (Step, bool) {
	f.off, f.sweep = vec{}, still
	if len(f.route) == 0 {
		f.route, f.tourAt = nil, now.Add(tourAgain)
		return Step{}, false
	}
	s := Step{Place: f.route[0]}
	f.route, f.tourAt = f.route[1:], time.Time{}
	return s, true
}

// Searching tells whether a round is going on, so every picture should be looked at.
func (f *Follower) Searching() bool { return f.route != nil }
