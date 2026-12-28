// Package steer turns cameras: when somebody holds an arrow, to a stored place, or after the dog.
package steer

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/tyesty/doggofon/internal/camera"
)

// ErrCannot means that the camera has no motor or stores no places.
var ErrCannot = errors.New("this camera cannot do that")

const (
	// A turn shows late in the picture, and every camera is late in its own way. So Doggofon measures
	// how long it takes until the picture starts to turn; lagFirst is assumed before that, and
	// lagRoom is how much longer it may take than the last time.
	lagFirst, lagRoom = 2000 * time.Millisecond, 1000 * time.Millisecond
	lagMin, lagMax    = 200 * time.Millisecond, 8 * time.Second
	// late is how much later the motor stops than it should, and the colour pictures come than
	// the frames that show the turning.
	late = 500 * time.Millisecond
	// Nobody knows how long the way to a place takes. The picture tells: it is over once it is
	// calm, and after wayMax at the latest.
	wayMax     = 15 * time.Second
	calmShare  = 0.02
	calmFrames = 4
	// turnedShare is how much of the picture changes at least when the camera turns.
	turnedShare = 0.08
	// HandFor is how long the camera stays where somebody turned it.
	HandFor = 2 * time.Minute
	// stepLeast is how long a turn by hand lasts at least. An arrow that is only tapped would
	// otherwise stop the motor before it gets going.
	stepLeast = 600 * time.Millisecond
	// again is the pause after the camera did not obey.
	again = 30 * time.Second
	// commandMax is how long one command may take.
	commandMax = 8 * time.Second
)

// Camera turns one camera and knows when its picture says nothing because it turns.
type Camera struct {
	open func(context.Context) (camera.Control, error)
	now  func() time.Time

	// run lets one command pass at a time, in the order in which they came.
	run sync.Mutex

	mu  sync.Mutex
	ctl *camera.Control
	can camera.Can
	// known is set once it is clear what the camera can do; that does not change any more.
	known bool
	hand  time.Time
	// pressed is when the turn by hand began that goes on, moves counts the orders for it. It is over by
	// itself when no new one comes.
	pressed, over time.Time
	moves         int
	pause         time.Time
	busy          bool
	// The picture is blurred until then.
	latest time.Time
	// start is when the turn was ordered, took how long it lasts; 0 on the way to a place.
	start time.Time
	took  time.Duration
	// waiting is set until the turn shows in the picture, arrived once a place is reached.
	waiting, arrived bool
	lag              time.Duration
	calm, turn       int
}

// New prepares a camera; can is what is known about it already, if anything, open connects to it.
func New(can camera.Can, known bool, open func(context.Context) (camera.Control, error)) *Camera {
	return &Camera{can: can, known: known, open: open, now: time.Now, lag: lagFirst}
}

// Connect asks the camera what it can do, until it answers or the context ends.
func (c *Camera) Connect(ctx context.Context) {
	for wait := 5 * time.Second; ; wait = min(2*wait, 5*time.Minute) {
		try, cancel := context.WithTimeout(ctx, commandMax)
		_, err := c.control(try)
		cancel()
		if err == nil || ctx.Err() != nil {
			return
		}
		slog.Debug("camera control", "err", err)
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// Can tells what the camera is able to do; nothing as long as that is not known.
func (c *Camera) Can() camera.Can {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.can
}

func (c *Camera) control(ctx context.Context) (camera.Control, error) {
	c.mu.Lock()
	known := c.ctl
	c.mu.Unlock()
	if known != nil {
		return *known, nil
	}
	ctl, err := c.open(ctx)
	if err != nil {
		return ctl, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ctl = &ctl
	if !c.known {
		c.can, c.known = camera.Can{Move: ctl.Move != nil, Places: ctl.Presets != nil}, true
	}
	return ctl, nil
}

// command runs one command. The camera may have restarted since the last one, so a failure is
// tried once more on a new connection.
func (c *Camera) command(ctx context.Context, do func(context.Context, camera.Control) error) error {
	c.run.Lock()
	defer c.run.Unlock()
	ctx, cancel := context.WithTimeout(ctx, commandMax)
	defer cancel()
	var err error
	for range 2 {
		var ctl camera.Control
		if ctl, err = c.control(ctx); err != nil {
			return err
		}
		if err = do(ctx, ctl); err == nil || errors.Is(err, ErrCannot) || ctx.Err() != nil {
			return err
		}
		c.mu.Lock()
		c.ctl = nil
		c.mu.Unlock()
	}
	return err
}

// Move turns by hand. It ends by itself after the given time; a new call goes on.
func (c *Camera) Move(ctx context.Context, pan, tilt float64, d time.Duration) error {
	c.byHand()
	err := c.move(ctx, pan, tilt, d)
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	if c.moves++; err == nil {
		if c.pressed.IsZero() || now.After(c.over) {
			c.pressed = now
			slog.Info("turned by hand", "pan", pan, "tilt", tilt)
		}
		c.over = now.Add(d)
	}
	return err
}

func (c *Camera) move(ctx context.Context, pan, tilt float64, d time.Duration) error {
	return c.command(ctx, func(ctx context.Context, ctl camera.Control) error {
		if ctl.Move == nil {
			return ErrCannot
		}
		return c.blurred(d, func() error { return ctl.Move.Move(ctx, pan, tilt, d) })
	})
}

// Stop ends a movement by hand, but not before it shows.
func (c *Camera) Stop(ctx context.Context) error {
	c.byHand()
	c.mu.Lock()
	moves, rest := c.moves, time.Duration(0)
	if !c.pressed.IsZero() {
		rest = c.pressed.Add(stepLeast).Sub(c.now())
	}
	c.pressed = time.Time{}
	c.mu.Unlock()
	if rest > 0 {
		select {
		case <-time.After(rest):
		case <-ctx.Done():
			return ctx.Err() // it ends by itself
		}
		c.mu.Lock()
		newer := c.moves != moves
		c.mu.Unlock()
		if newer {
			return nil // somebody turns on already
		}
	}
	return c.halt(ctx)
}

func (c *Camera) halt(ctx context.Context) error {
	return c.command(ctx, func(ctx context.Context, ctl camera.Control) error {
		if ctl.Move == nil {
			return ErrCannot
		}
		return ctl.Move.Stop(ctx)
	})
}

// Places lists what the camera has stored.
func (c *Camera) Places(ctx context.Context) (list []camera.Preset, err error) {
	err = c.command(ctx, func(ctx context.Context, ctl camera.Control) error {
		if ctl.Presets == nil {
			return ErrCannot
		}
		list, err = ctl.Presets.List(ctx)
		return err
	})
	return list, err
}

// GoTo turns to a stored place because somebody wants to look there.
func (c *Camera) GoTo(ctx context.Context, id string) error {
	c.byHand()
	return c.goTo(ctx, id)
}

func (c *Camera) goTo(ctx context.Context, id string) error {
	return c.command(ctx, func(ctx context.Context, ctl camera.Control) error {
		if ctl.Presets == nil {
			return ErrCannot
		}
		return c.blurred(0, func() error { return ctl.Presets.GoTo(ctx, id) })
	})
}

// SavePlace stores where the camera looks right now.
func (c *Camera) SavePlace(ctx context.Context, name string) error {
	return c.command(ctx, func(ctx context.Context, ctl camera.Control) error {
		if ctl.Presets == nil {
			return ErrCannot
		}
		return ctl.Presets.Save(ctx, name)
	})
}

// RemovePlace forgets a stored place.
func (c *Camera) RemovePlace(ctx context.Context, id string) error {
	return c.command(ctx, func(ctx context.Context, ctl camera.Control) error {
		if ctl.Presets == nil {
			return ErrCannot
		}
		return ctl.Presets.Remove(ctx, id)
	})
}

func (c *Camera) byHand() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.hand = c.now()
}

// Ready tells whether the last order has reached the camera.
func (c *Camera) Ready() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return !c.busy
}

// Free tells whether the camera may be turned after the dog right now. It stays for the given time
// where somebody turned it.
func (c *Camera) Free(hand time.Duration) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	return c.can.Move && !now.Before(c.pause) && (c.hand.IsZero() || now.Sub(c.hand) >= hand)
}

// Do carries out a step after the dog in the background. The picture counts as blurred at once.
func (c *Camera) Do(ctx context.Context, s Step) {
	c.mu.Lock()
	c.busy = true
	c.mu.Unlock()
	go func() {
		var err error
		switch {
		case s.Place != "":
			err = c.goTo(ctx, s.Place)
		case s.Stop:
			err = c.halt(ctx)
		default:
			err = c.move(ctx, s.Pan, s.Tilt, s.For)
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		c.busy = false
		if err != nil {
			c.pause = c.now().Add(again)
			slog.Warn("following the dog", "err", err)
		}
	}()
}

// blurred orders a turn and marks the picture as useless until it is over; took is 0 when
// nobody knows how long it lasts.
func (c *Camera) blurred(took time.Duration, order func() error) error {
	c.blur(took)
	begin := c.now()
	err := order()
	if c.now().Sub(begin) > time.Second {
		c.blur(took) // a slow camera has only just begun
	}
	return err
}

func (c *Camera) blur(took time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	first := !now.Before(c.latest)
	if first {
		c.turn++
	}
	c.start, c.took, c.calm, c.arrived = now, took, 0, false
	// While it still turns from before, the picture does not tell when this one begins.
	c.waiting = first
	c.latest = now.Add(c.lag + lagRoom + took + late)
	if took == 0 {
		c.latest = now.Add(wayMax)
	}
}

// Frame takes how much of the picture changed and tells whether it is blurred.
func (c *Camera) Frame(share float64) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	if !now.Before(c.latest) {
		if c.waiting && !c.busy {
			// It never showed: the camera is at its end, or later than thought.
			c.waiting, c.lag = false, min(c.lag*3/2, lagMax)
		}
		return c.busy
	}
	if c.waiting && share >= turnedShare {
		c.waiting = false
		// It may have been the dog instead, so one early sign does not change much.
		begun := c.start.Add(max(now.Sub(c.start), c.lag*3/4))
		if c.turn == 1 {
			begun = now // nothing measured yet
		}
		c.lag = min(max((c.lag+now.Sub(c.start))/2, lagMin), lagMax)
		if c.took > 0 {
			c.latest = begun.Add(c.took + late)
		}
	}
	if c.took > 0 || c.arrived {
		return true
	}
	if c.waiting && now.Sub(c.start) < c.lag+lagRoom {
		return true
	}
	if c.calm++; share > calmShare {
		c.calm = 0
	}
	if c.calm >= calmFrames {
		c.arrived, c.latest = true, now.Add(late)
	}
	return true
}

// Turn counts the turns and tells whether one is going on.
func (c *Camera) Turn() (n int, blurred bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.turn, c.busy || c.now().Before(c.latest)
}

// Lag is how late a turn shows in the picture.
func (c *Camera) Lag() time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.lag
}
