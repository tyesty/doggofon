package watch

import (
	"context"
	"log/slog"
	"math"
	"time"

	"github.com/tyesty/doggofon/internal/camera"
	"github.com/tyesty/doggofon/internal/motion"
	"github.com/tyesty/doggofon/internal/steer"
	"github.com/tyesty/doggofon/internal/store"
	"github.com/tyesty/doggofon/internal/vision"
)

// steering is how a camera is turned; empty for one without a motor.
type steering struct {
	steer    *steer.Camera
	follower *steer.Follower
	follow   bool
	// testUntil is when a test ends in which the camera follows people instead of the dog.
	testUntil time.Time
	// turnedAt is when the follower last turned the camera.
	turnedAt time.Time
	// heat tells where the picture changed since the last look.
	heat []uint16
	// last is the frame before this one.
	last []byte
	// turn is the last one the frames have shown.
	turn int
	// asking is set while the places are read for a search.
	asking bool
	ctx    context.Context
}

// Steering is what the interface needs to know to turn a camera.
type Steering struct {
	// Places tells whether the camera can store places.
	Places bool `json:"places"`
	// Follow is whether the camera follows the dog during a session.
	Follow bool `json:"follow"`
	// TestUntil is set while the camera follows people, to try it out without the dog.
	TestUntil *time.Time `json:"testUntil,omitempty"`
}

const (
	settingFollow = "follow."
	// restlessShare of the changes must lie on a dog for it to count as moving.
	restlessShare = 0.25
	// attentiveFor is how long after a turn every picture is looked at.
	attentiveFor = 6 * time.Second
	// testFor is how long a test lasts, testHand how long it waits after somebody turned the camera.
	testFor  = 5 * time.Minute
	testHand = 5 * time.Second
)

// prepare finds out whether a camera can be turned.
func (h *Hub) prepare(ctx context.Context, c *watched) {
	if h.Kinds == nil {
		return
	}
	d, err := h.Kinds.Get(c.Kind)
	if err == nil {
		c.treater, _ = d.(camera.Treater)
	}
	ctl, ok := d.(camera.Controllable)
	if err != nil || !ok {
		return
	}
	one := camera.Camera{ID: c.ID, Config: c.Config}
	v, err := h.db.Setting(settingFollow + c.ID)
	if err != nil {
		slog.Error("follow", "err", err)
	}
	can, known := ctl.Can(c.Config)
	c.steering = steering{ctx: ctx, follow: v == "1", follower: steer.NewFollower(),
		steer: steer.New(can, known, func(ctx context.Context) (camera.Control, error) { return ctl.Control(ctx, one) })}
	if known {
		return
	}
	h.work.Add(1)
	go func() {
		defer h.work.Done()
		c.steer.Connect(ctx)
	}()
}

func (c *watched) steerNow() *Steering {
	if c.steer == nil || !c.steer.Can().Move {
		return nil
	}
	s := &Steering{Places: c.steer.Can().Places, Follow: c.follow}
	if c.testing() {
		until := c.testUntil
		s.TestUntil = &until
	}
	return s
}

// view counts the views of a camera and tells whether the picture is blurred.
func (c *watched) view() (n int, blurred bool) {
	if c.steer == nil {
		return 0, false
	}
	return c.steer.Turn()
}

// keep takes a frame during which the camera stands still.
func (c *watched) keep(n int, now time.Time, frame []byte) {
	if c.steer != nil {
		c.last = append(c.last[:0], frame...)
		c.follower.Frame(n, now, 0, 0, true)
	}
}

// pass measures from one frame to the next how the camera turns. Before and after a turn, too
// little may be the same, above all when somebody walks close by.
func (c *watched) pass(n int, now time.Time, frame []byte) {
	var x, y float64
	ok := len(c.last) == len(frame)
	if ok {
		x, y, ok = motion.Shift(c.last, frame)
	}
	c.last = append(c.last[:0], frame...)
	c.follower.Frame(n, now, x, y, ok)
}

// trace writes down what the follower does, during a test for everybody to see.
func (c *watched) trace(what string, args ...any) {
	level := slog.LevelDebug
	if c.testing() {
		level = slog.LevelInfo
	}
	slog.Log(context.Background(), level, "follow: "+what, append([]any{"camera", c.ID}, args...)...)
}

// Steer returns what turns a camera.
func (h *Hub) Steer(id string) (*steer.Camera, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	c := h.cameras[id]
	if c == nil {
		return nil, store.ErrNotFound
	}
	if c.steer == nil {
		return nil, steer.ErrCannot
	}
	return c.steer, nil
}

// SetFollow chooses whether a camera follows the dog.
func (h *Hub) SetFollow(id string, on bool) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	c := h.cameras[id]
	if c == nil {
		return store.ErrNotFound
	}
	if c.steer == nil {
		return steer.ErrCannot
	}
	v := ""
	if on {
		v = "1"
	}
	if err := h.db.SetSetting(settingFollow+id, v); err != nil {
		return err
	}
	c.follow, c.follower = on, c.follower.Fresh()
	return nil
}

// Test lets a camera follow people for a while, or ends that. It is not possible while the dog is
// alone, and nothing of it is recorded.
func (h *Hub) Test(id string, on bool) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	c := h.cameras[id]
	if c == nil {
		return store.ErrNotFound
	}
	if c.steer == nil {
		return steer.ErrCannot
	}
	if on && h.session != nil {
		return ErrRunning
	}
	c.endTest()
	if on {
		c.testUntil = time.Now().Add(testFor)
	}
	return nil
}

func (c *watched) testing() bool { return !c.testUntil.IsZero() }

func (c *watched) endTest() {
	if c.steer != nil {
		c.testUntil, c.follower = time.Time{}, c.follower.Fresh()
	}
}

// free tells whether Doggofon may turn the camera now.
func (c *watched) free() bool {
	if c.testing() {
		return c.steer.Free(testHand)
	}
	return c.steer.Free(steer.HandFor)
}

// chasing tells whether a camera follows right now. While somebody is at home it stands still,
// except for a test.
func (h *Hub) chasing(c *watched) bool {
	return c.steer != nil && (c.follow && h.session != nil || c.testing())
}

// attentive tells whether every picture has to be looked at, because the camera has just turned.
func (h *Hub) attentive(c *watched, now time.Time) bool {
	return h.chasing(c) && (c.follower.Searching() || now.Sub(c.turnedAt) < attentiveFor)
}

// chase turns the camera after the dog, or after people in a test.
func (h *Hub) chase(c *watched, n int, now time.Time, seen vision.Seen) {
	heat := c.heat
	c.heat = nil
	if !h.chasing(c) {
		return
	}
	found, others := seen.Dogs, len(seen.People) > 0
	if c.testing() {
		found, others = seen.People, len(seen.Dogs) > 0
	}
	dogs := make([]steer.Dog, 0, len(found))
	for _, b := range found {
		dogs = append(dogs, steer.Dog{Box: b, Moving: restless(b, heat)})
	}
	if len(dogs) == 0 && !others {
		if b, ok := hottest(heat); ok && c.follower.Near(now, (b.X0+b.X1)/2, (b.Y0+b.Y1)/2) {
			dogs = append(dogs, steer.Dog{Box: b, Moving: true, Guess: true})
		}
	}
	c.trace("look", "recognised", len(found), "at", dogs, "free", c.free(), "camera", c.follower)
	if s, ok := c.follower.Look(n, now, dogs, c.free(), c.steer.Ready()); ok {
		h.step(c, now, s)
	}
}

func (h *Hub) step(c *watched, now time.Time, s steer.Step) {
	c.turnedAt = now
	c.trace("turn", "step", s)
	c.steer.Do(c.ctx, s)
}

// searchDog looks at the stored places when the dog has left the picture and no other camera sees it.
func (h *Hub) searchDog(c *watched, now time.Time) {
	if c.testing() && now.After(c.testUntil) {
		c.endTest()
	}
	if !h.chasing(c) || c.asking || !c.free() || !c.steer.Ready() || !c.steer.Can().Places {
		return
	}
	if _, blurred := c.view(); blurred || !c.tracker.hasPicture(now) {
		return
	}
	if s, ok := c.follower.Tick(now); ok {
		h.step(c, now, s)
		return
	}
	if !c.follower.Lost(now) {
		return
	}
	for _, o := range h.cameras {
		if s := o.tracker.Status(now); o != c && s.Picture && s.Dog && !c.testing() {
			return
		}
	}
	c.asking = true
	follower := c.follower
	go func() {
		places, err := c.steer.Places(c.ctx)
		if err != nil {
			slog.Warn("places", "err", err)
		}
		h.mu.Lock()
		defer h.mu.Unlock()
		c.asking = false
		now := time.Now()
		if !h.chasing(c) || c.follower != follower || !follower.Lost(now) || !c.free() {
			return
		}
		if s, ok := follower.Search(now, places); ok {
			h.step(c, now, s)
		}
	}()
}

// hottest is the part of the picture where it changes, if enough does.
func hottest(heat []uint16) (vision.Box, bool) {
	const enough = 0.01 // of the picture
	var n, count, x, y, xx, yy float64
	for i, v := range heat {
		if v == 0 {
			continue
		}
		px, py, w := (float64(i%motion.Width)+0.5)/motion.Width, (float64(i/motion.Width)+0.5)/motion.Height, float64(v)
		count++
		n, x, y, xx, yy = n+w, x+w*px, y+w*py, xx+w*px*px, yy+w*py*py
	}
	if count < enough*motion.FrameSize {
		return vision.Box{}, false
	}
	x, y = x/n, y/n
	dx, dy := math.Sqrt(max(xx/n-x*x, 0)), math.Sqrt(max(yy/n-y*y, 0))
	return vision.Box{X0: x - dx, Y0: y - dy, X1: x + dx, Y1: y + dy}, true
}

// restless tells whether a good part of the changes lies on a dog.
func restless(b vision.Box, heat []uint16) bool {
	b = b.Grow(0.2)
	var all, here float64
	for i, v := range heat {
		all += float64(v)
		if b.Has((float64(i%motion.Width)+0.5)/motion.Width, (float64(i/motion.Width)+0.5)/motion.Height) {
			here += float64(v)
		}
	}
	return all > 0 && here/all >= restlessShare
}
