package steer

import (
	"math"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/tyesty/doggofon/internal/camera"
	"github.com/tyesty/doggofon/internal/camera/cameratest"
	"github.com/tyesty/doggofon/internal/vision"
)

// room runs a follower against the simulated camera: four frames a second that are half a second
// old, and it takes a moment to look at one. It is how a real stream behaves.
type room struct {
	t      *testing.T
	sim    *cameratest.Sim
	f      *Follower
	now    time.Time
	begin  time.Time
	dog    func(s float64) (pan, tilt float64)
	toy    *[2]float64
	hidden bool
	// reach is how near to the edge the dog is still recognised.
	reach float64
	// quick is how many times faster the motor is than a Tapo.
	quick       float64
	turns, tour int
	// seen counts the moments with the dog in the picture, all of them count. away is the longest
	// time without it.
	seen, all  int
	gone, away time.Duration
	frame      int
	was        vec
	past       []past
	until      time.Time
}

type past struct {
	pose vec
	s    float64
}

const (
	fine  = 50 * time.Millisecond
	tick  = 250 * time.Millisecond
	old   = 500 * time.Millisecond
	think = 150 * time.Millisecond
	// tapo turns the 60 degrees a second of the simulation into those of a C230.
	tapo = 0.67
)

func newRoom(t *testing.T) *room {
	r := &room{t: t, sim: cameratest.NewSim(), f: NewFollower(), now: time.Unix(1e9, 0), quick: 1}
	r.sim.Now = func() time.Time { return r.now }
	return r
}

func (r *room) looks() vec {
	pan, tilt := r.sim.At()
	return vec{pan / 90, -tilt / 50}
}

func (r *room) run(seconds int) {
	r.begin = r.now
	r.past = nil
	for i := range seconds * int(time.Second/fine) {
		s := (time.Duration(i) * fine).Seconds()
		r.now = r.now.Add(fine)
		r.past = append(r.past, past{r.looks(), s})
		if r.dog != nil {
			r.all++
			if _, _, in := r.sim.See(r.dog(s)); in {
				r.seen, r.gone = r.seen+1, 0
			} else {
				r.gone += fine
				r.away = max(r.away, r.gone)
			}
		}
		if i%int(tick/fine) == 0 {
			r.look(r.past[max(0, len(r.past)-1-int(old/fine))])
		}
	}
}

func (r *room) look(p past) {
	const w, h = 0.12, 0.16
	ctx := r.t.Context()
	list, _ := r.sim.List(ctx)
	r.frame++
	d := p.pose.minus(r.was)
	r.was = p.pose
	r.f.Frame(r.frame, r.now, d[0], d[1], true)
	if r.now.Before(r.until) {
		return // on the way to a place
	}
	still := d.longest() < 0.005
	var dogs []Dog
	add := func(pan, tilt float64, moving bool) {
		x, y := 0.5+pan/90-p.pose[0], 0.5-tilt/50-p.pose[1]
		if x > r.reach && x < 1-r.reach && y > r.reach && y < 1-r.reach {
			dogs = append(dogs, Dog{vision.Box{X0: max(x-w, 0), Y0: max(y-h, 0), X1: min(x+w, 1), Y1: min(y+h, 1)}, moving && still, false})
		}
	}
	if r.dog != nil && !r.hidden {
		pan, tilt := r.dog(p.s)
		before, _ := r.dog(max(p.s-0.5, 0))
		add(pan, tilt, math.Abs(pan-before) > 0.2)
	}
	if r.toy != nil {
		add(r.toy[0], r.toy[1], false)
	}
	later := r.now.Add(think)
	step, ok := r.f.Look(r.frame, later, dogs, true, true)
	if !ok {
		if step, ok = r.f.Tick(r.now); !ok && r.f.Lost(r.now) {
			step, ok = r.f.Search(r.now, list)
		}
	}
	switch {
	case !ok:
	case step.Place != "":
		r.tour++
		_ = r.sim.GoTo(ctx, step.Place)
		r.until = r.now.Add(5 * time.Second)
	case step.Stop:
		_ = r.sim.Stop(ctx)
	default:
		r.turns++
		took := step.For
		if a := r.looks(); r.past[max(0, len(r.past)-2)].pose == a {
			took -= startup
		}
		_ = r.sim.Move(ctx, step.Pan*r.quick*tapo, step.Tilt*r.quick*tapo, took)
	}
}

func (r *room) offset() float64 {
	pan, tilt := r.dog(0)
	x, y, _ := r.sim.See(pan, tilt)
	return math.Max(math.Abs(x-0.5), math.Abs(y-0.5))
}

// The dog walks up and down without a rest over more than the camera sees at once.
func TestFollowsAWalkingDog(t *testing.T) {
	for _, quick := range []float64{0.5, 1, 3} {
		r := newRoom(t)
		r.quick = quick
		r.dog = func(s float64) (float64, float64) { return 100 * math.Sin(s/20), -10 + 12*math.Sin(s/20) }
		r.run(600)
		if share := float64(r.seen) / float64(r.all); share < 0.95 {
			t.Errorf("motor %vx: saw the dog in %.0f%% of the pictures", quick, share*100)
		}
	}
}

// errands is a dog that walks to some place, stays there for a while and goes on.
func errands(seed uint64, fast float64) func(float64) (float64, float64) {
	r := rand.New(rand.NewPCG(seed, 1))
	at := []float64{}
	pos := 0.0
	for len(at) < 700 {
		to := r.Float64()*200 - 100
		v := fast * (0.6 + 0.8*r.Float64())
		for math.Abs(to-pos) > v {
			pos += math.Copysign(v, to-pos)
			at = append(at, pos)
		}
		pos = to
		for range 10 + r.IntN(30) {
			at = append(at, pos)
		}
	}
	return func(s float64) (float64, float64) {
		s = max(s, 0)
		i := int(s)
		return at[i] + (at[i+1]-at[i])*(s-float64(i)), -10
	}
}

// The limits lie a little below what it reaches. A camera that stands still sees about half.
func TestFollowsErrands(t *testing.T) {
	for _, c := range []struct{ fast, quick, want float64 }{{8, 0.5, 0.99}, {8, 1, 0.99}, {8, 3, 0.95}, {25, 1, 0.98}, {25, 3, 0.9}, {40, 1, 0.94}} {
		seen, all := 0, 0
		for seed := range uint64(40) {
			r := newRoom(t)
			r.quick, r.dog = c.quick, errands(seed, c.fast)
			r.run(600)
			seen, all = seen+r.seen, all+r.all
		}
		if share := float64(seen) / float64(all); share < c.want {
			t.Errorf("dog with %v degrees a second, motor %vx: saw it in %.0f%% of the pictures", c.fast, c.quick, share*100)
		}
	}
}

func TestCentresAndThenStandsStill(t *testing.T) {
	for _, quick := range []float64{0.4, 1, 2} {
		r := newRoom(t)
		r.quick = quick
		still := 0.0
		r.dog = func(s float64) (float64, float64) {
			if s < 30 {
				return 38 + s/20*11, 15 // it moves a little where it is
			}
			return 38 + 30.0/20*11, 15
		}
		r.run(45)
		r.dog = func(float64) (float64, float64) { return 38 + 30.0/20*11, 15 }
		if still = r.offset(); still > 0.3 {
			t.Errorf("motor %vx: dog is %.2f from the middle", quick, still)
		}
		n := r.turns
		r.run(300)
		if r.turns != n {
			t.Errorf("motor %vx: %d turns for a sleeping dog", quick, r.turns-n)
		}
	}
}

func TestLeavesASoftToyAlone(t *testing.T) {
	r := newRoom(t)
	r.toy = &[2]float64{35, 10}
	r.run(300)
	r.seen = 0
	if r.turns != 0 {
		t.Errorf("%d turns for a soft toy", r.turns)
	}
	r.dog = func(s float64) (float64, float64) { return -20 - 40*math.Abs(math.Sin(s/15)), 0 }
	r.run(200)
	if share := float64(r.seen) / 4000; share < 0.93 {
		t.Errorf("followed the toy instead of the dog: %.2f", share)
	}
}

// At the end of its range the camera must not go on trying.
func TestGivesUpAtTheEnd(t *testing.T) {
	r := newRoom(t)
	_ = r.sim.Move(t.Context(), 1, 0, 5*time.Second)
	r.now = r.now.Add(6 * time.Second)
	r.dog = func(s float64) (float64, float64) { return 205 + 3*math.Sin(s), 0 }
	r.run(120)
	if r.turns > 10 {
		t.Errorf("%d turns against the end", r.turns)
	}
}

func TestSearchesOnlyADogThatLeft(t *testing.T) {
	r := newRoom(t)
	r.dog = func(s float64) (float64, float64) { return 5, 0 }
	r.run(20)
	r.hidden = true // curled up, not recognised any more
	r.run(200)
	if r.tour != 0 {
		t.Errorf("searched for a dog that sleeps in the picture: %d", r.tour)
	}

	r = newRoom(t)
	_ = r.sim.Move(t.Context(), 0, 0, 0)
	r.dog = func(s float64) (float64, float64) { return 40, 0 } // at the edge, then gone
	r.run(3)
	r.hidden = true
	r.run(120)
	if r.tour != 3 {
		t.Errorf("%d places instead of both and back to the first", r.tour)
	}
	if pan, _ := r.sim.At(); pan != 0 {
		t.Errorf("does not wait at the first place: %v", pan)
	}
	r.run(300)
	if r.tour != 3 {
		t.Error("the next round came too soon")
	}

	r = newRoom(t)
	r.dog = func(s float64) (float64, float64) { return 40, 0 }
	r.run(3)
	r.dog = func(s float64) (float64, float64) { return -85, -10 } // it is on the sofa now
	r.run(120)
	if pan, _ := r.sim.At(); pan != -80 || r.tour != 2 {
		t.Errorf("did not stay with the dog: %v after %d places", pan, r.tour)
	}
}

// Cut off by the edge the dog is not recognised, so it vanishes well before it. Doggofon goes after it
// and then back to where it saw the dog last.
func TestGoesAfterADogThatVanishesAndBack(t *testing.T) {
	for _, dir := range [][2]float64{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
		r := newRoom(t)
		r.reach = 0.15
		r.dog = func(s float64) (float64, float64) { return dir[0] * min(s, 4) * 20, dir[1] * min(s, 4) * 9 }
		r.run(3)
		r.hidden = true
		far := 0.0
		for range 25 {
			r.run(1)
			pan, tilt := r.sim.At()
			far = max(far, pan*dir[0]+tilt*dir[1])
		}
		if want := 70*math.Abs(dir[0]) + 25*math.Abs(dir[1]); far < want {
			t.Errorf("%v: went only %.0f degrees after it", dir, far)
		}
		pan, tilt := r.sim.At()
		if back := pan*dir[0] + tilt*dir[1]; back > far*0.75 {
			t.Errorf("%v: did not come back: %.0f of %.0f", dir, back, far)
		}
		n := r.turns
		if r.run(4); r.turns != n {
			t.Errorf("%v: restless afterwards", dir)
		}
	}
}

// Somebody walks closely past the camera and on, as in the third test in the hallway: where they
// were in the room was measured there.
func TestKeepsUpWithTheWalkInTheHallway(t *testing.T) {
	way := [][2]float64{{0, 0.15}, {3, 0.1}, {5, -0.05}, {6, -0.2}, {10, -1.4}, {13, -1.76}, {18, -1.8}, {19, -1.55}, {21, -1}, {24, -0.9}, {30, -0.8}, {31, -0.6}, {33, -0.05}, {41, 0}, {42, -0.2}, {46, -1.4}, {60, -1.7}}
	r := newRoom(t)
	r.reach = 0.1
	r.dog = func(s float64) (float64, float64) {
		for i := 1; i < len(way); i++ {
			if a, b := way[i-1], way[i]; s < b[0] {
				return 90 * (a[1] + (b[1]-a[1])*(s-a[0])/(b[0]-a[0])), 0
			}
		}
		return 90 * way[len(way)-1][1], 0
	}
	r.run(60)
	if share := float64(r.seen) / float64(r.all); share < 0.95 || r.away > 2*time.Second {
		t.Errorf("in the picture for %.0f%%, away for %v", share*100, r.away)
	}
}

// A camera that ignores an order is told again.
func TestTellsADeafCameraAgain(t *testing.T) {
	a := newAlone()
	for range 3 {
		a.look(seenAt(0.4, 0.3, 0.6, 0.7))
	}
	n := 0
	for range 40 {
		if s, ok := a.look(seenAt(0.75, 0.3, 0.95, 0.7)); ok && s.Pan > 0 {
			n++
		}
	}
	if n < 2 || n > 8 {
		t.Errorf("told %d times", n)
	}
}

func TestWithoutPlacesItWaits(t *testing.T) {
	a := newAlone()
	a.look(Dog{Box: vision.Box{X0: 0, Y0: 0.4, X1: 0.2, Y1: 0.6}})
	now := a.now.Add(time.Minute)
	if !a.f.Lost(now) {
		t.Fatal("not lost")
	}
	if _, ok := a.f.Search(now, []camera.Preset{}); ok || a.f.Searching() || a.f.Lost(now) {
		t.Error("searches without places")
	}
}

// Real boxes from the first tests in the hallway.
func TestStaysOnSomebodyWhoFillsThePicture(t *testing.T) {
	a := newAlone()
	for _, y := range []float64{0.17, 0.14, 0.13, 0.11, 0.08, 0.06} {
		if _, ok := a.look(seenAt(0.47, y, 0.58, 0.66)); ok {
			t.Fatal("turned too early")
		}
	}
	s, ok := a.look(seenAt(0.46, 0.02, 0.59, 0.70))
	if !ok || s.Tilt <= 0 {
		t.Fatal("does not look up to the head")
	}
	for range 4 {
		a.n, a.now = a.n+1, a.now.Add(tick)
		a.f.Frame(a.n, a.now, 0, -0.1, true)
	}
	a.now = a.now.Add(2 * time.Second)
	if s, ok := a.look(seenAt(0.43, 0.15, 0.66, 1)); ok {
		t.Errorf("tilts back: %v", s)
	}
}

func TestLetsSomebodyComeIn(t *testing.T) {
	a := newAlone()
	for i, x := range []float64{0.15, 0.32, 0.45, 0.55} {
		if s, ok := a.look(seenAt(max(0, x-0.25), 0, x, 0.98)); ok {
			t.Errorf("picture %d: turned %v", i, s)
		}
	}
}

func TestMovementMayBeTheDogForAWhile(t *testing.T) {
	a := newAlone()
	a.look(seenAt(0.4, 0.4, 0.6, 0.6))
	if a.f.Near(a.now, 0.02, 0.5) {
		t.Error("too far away for now")
	}
	if a.now = a.now.Add(2 * time.Second); !a.f.Near(a.now, 0.02, 0.5) {
		t.Error("it may have walked there")
	}
	guess := seenAt(0.3, 0.4, 0.5, 0.6)
	guess.Guess = true
	a.look(guess)
	if a.now = a.now.Add(4 * time.Second); a.f.Near(a.now, 0.4, 0.5) {
		t.Error("a guess must not keep itself alive")
	}
}

func TestSetsOffQuicklyWithTheDog(t *testing.T) {
	a := newAlone()
	for range 6 {
		a.look(seenAt(0.41, 0.26, 0.55, 0.79))
	}
	a.look(seenAt(0.46, 0.26, 0.60, 0.79))
	if s, ok := a.look(seenAt(0.575, 0.26, 0.715, 0.79)); !ok || s.Pan < 1 {
		t.Fatalf("too slow for its pace: %v", s)
	}
}

// alone runs a follower on boxes; the camera does what it is told, the picture shows it at once.
type alone struct {
	f   *Follower
	now time.Time
	n   int
}

func (a *alone) look(dogs ...Dog) (Step, bool) {
	a.now = a.now.Add(tick)
	a.n++
	a.f.Frame(a.n, a.now, 0, 0, true)
	return a.f.Look(a.n, a.now, dogs, true, true)
}

func newAlone() *alone { return &alone{f: NewFollower(), now: time.Unix(1e9, 0)} }

func seenAt(x0, y0, x1, y1 float64) Dog {
	return Dog{Box: vision.Box{X0: x0, Y0: y0, X1: x1, Y1: y1}, Moving: true}
}

// Whatever the first guess about the lag is, the camera must not swing to and fro.
func TestDoesNotSwing(t *testing.T) {
	for _, lag := range []time.Duration{200 * time.Millisecond, time.Second, 2 * time.Second} {
		r := newRoom(t)
		r.quick, r.f.lag = 1.5, lag
		r.dog = func(s float64) (float64, float64) { return min(20+s*25, 100) + math.Mod(s, 0.5), -min(s*10, 15) }
		r.run(12)
		if r.turns > 16 || r.seen < r.all*9/10 {
			t.Errorf("lag %v: %d orders, in the picture for %d of %d, %v", lag, r.turns, r.seen, r.all, r.f)
		}
		if got := r.f.lag; got < 300*time.Millisecond || got > 800*time.Millisecond {
			t.Errorf("lag %v: thinks it is %v", lag, got)
		}
	}
}
