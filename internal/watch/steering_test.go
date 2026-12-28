package watch

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/tyesty/doggofon/internal/camera"
	"github.com/tyesty/doggofon/internal/camera/cameratest"
	"github.com/tyesty/doggofon/internal/motion"
	"github.com/tyesty/doggofon/internal/steer"
	"github.com/tyesty/doggofon/internal/store"
	"github.com/tyesty/doggofon/internal/vision"
)

// A turning camera is neither movement nor calm nor a gap.
func TestBlurChangesNothing(t *testing.T) {
	now, opened := time.Unix(1e9, 0), 0
	tr := NewTracker(DefaultTuning())
	tr.OnOpen = func(e *Episode) {
		if e.Kind == KindMoving || e.Kind == KindNoPicture {
			opened++
		}
	}
	step := func(n int, do func()) {
		for range n {
			now = now.Add(250 * time.Millisecond)
			do()
		}
	}
	tr.Motion(now, 0)
	step(120, func() { tr.Blur(now) })
	if opened != 0 || !tr.Status(now).Picture {
		t.Errorf("%d episodes while the camera turned", opened)
	}
	step(8, func() { tr.Motion(now, 0.1) })
	step(120, func() { tr.Blur(now) }) // longer than RestAfter
	step(8, func() { tr.Motion(now, 0.1) })
	if opened != 1 || tr.open[KindMoving] == nil {
		t.Errorf("one movement became %d", opened)
	}
}

// A test follows people without a session, and ends by itself and when the dog is alone.
func TestFollowsPeopleInATest(t *testing.T) {
	sim := cameratest.NewSim()
	c := &watched{tracker: NewTracker(DefaultTuning())}
	c.steering = steering{ctx: t.Context(), follow: true, follower: steer.NewFollower(),
		steer: steer.New(camera.Can{}, false, func(ctx context.Context) (camera.Control, error) { return sim.Control(ctx, camera.Camera{}) })}
	c.steer.Connect(t.Context())
	h := &Hub{cameras: map[string]*watched{"a": c}}
	at := func(x float64) []vision.Box { return []vision.Box{{X0: x - 0.1, Y0: 0.3, X1: x + 0.1, Y1: 0.8}} }
	heat := make([]uint16, motion.FrameSize)
	for i := range heat {
		heat[i] = 1
	}
	heat[45*motion.Width+144] = 60000
	person := vision.Seen{People: at(0.9)}
	now, n := time.Now(), 0
	chase := func(seen vision.Seen) {
		for range 2 { // one look does not tell where somebody is going
			now = now.Add(250 * time.Millisecond)
			c.heat = slices.Clone(heat)
			c.follower.Frame(n, now, 0, 0, true)
			h.chase(c, n, now, seen)
			n++
		}
	}
	if chase(person); !c.turnedAt.IsZero() {
		t.Fatal("follows people without a test")
	}
	if err := h.Test("a", true); err != nil || c.steerNow().TestUntil == nil {
		t.Fatal(err)
	}
	if chase(vision.Seen{Dogs: at(0.9)}); !c.turnedAt.IsZero() {
		t.Error("follows the dog in a test")
	}
	if chase(person); c.turnedAt.IsZero() {
		t.Error("does not follow people in a test")
	}
	if h.searchDog(c, time.Now().Add(testFor+time.Second)); c.testing() || h.chasing(c) {
		t.Error("the test does not end")
	}
	h.session = &store.Session{}
	if err := h.Test("a", true); !errors.Is(err, ErrRunning) {
		t.Error("a test while the dog is alone")
	}
}

func TestRestless(t *testing.T) {
	heat := make([]uint16, motion.FrameSize)
	b := vision.Box{X0: 0.4, Y0: 0.4, X1: 0.6, Y1: 0.6}
	if restless(b, nil) || restless(b, heat) {
		t.Error("nothing changed")
	}
	heat[45*motion.Width+80] = 5
	if !restless(b, heat) || restless(vision.Box{X1: 0.2, Y1: 0.2}, heat) {
		t.Error("the wrong place")
	}
}
