package steer

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/tyesty/doggofon/internal/camera"
	"github.com/tyesty/doggofon/internal/camera/cameratest"
)

// stream shows a turn some time after it was ordered, four frames a second.
type stream struct {
	c   *Camera
	now time.Time
	lag time.Duration
}

func newStream(t *testing.T, lag time.Duration) *stream {
	s := &stream{now: time.Unix(1e9, 0), lag: lag}
	sim := cameratest.NewSim()
	s.c = New(camera.Can{}, false, func(ctx context.Context) (camera.Control, error) { return sim.Control(ctx, camera.Camera{}) })
	s.c.now = func() time.Time { return s.now }
	s.c.Connect(t.Context())
	return s
}

// watch shows a turn that lasts so long and returns when the picture was clear again.
func (s *stream) watch(turning time.Duration) time.Duration {
	begin := s.now
	for s.now.Sub(begin) < 30*time.Second {
		s.now = s.now.Add(250 * time.Millisecond)
		share := 0.001
		if at := s.now.Sub(begin) - s.lag; at > 0 && at <= turning {
			share = 0.4
		}
		if !s.c.Frame(share) {
			break
		}
	}
	return s.now.Sub(begin)
}

func TestBlurLastsAsLongAsThePictureTurns(t *testing.T) {
	for _, lag := range []time.Duration{300 * time.Millisecond, 1500 * time.Millisecond, 4 * time.Second} {
		s := newStream(t, lag)
		for i := range 8 {
			if err := s.c.Move(t.Context(), 1, 0, time.Second); err != nil {
				t.Fatal(err)
			}
			got, over := s.watch(time.Second), lag+time.Second+late
			if i > 3 && got < over || i > 5 && got > over+time.Second {
				t.Errorf("lag %v, turn %d: clear after %v instead of %v", lag, i, got, over)
			}
			if _, blurred := s.c.Turn(); blurred {
				t.Error("the turn is over")
			}
		}
		_ = s.c.GoTo(t.Context(), "2")
		if got, over := s.watch(6*time.Second), lag+6*time.Second+late; got < over || got > over+2*time.Second {
			t.Errorf("lag %v: at the place after %v instead of %v", lag, got, over)
		}
		_ = s.c.GoTo(t.Context(), "1")
		if got := s.watch(time.Hour); got > wayMax+time.Second {
			t.Errorf("blurred for ever: %v", got)
		}
	}
}

func TestTurnedAndFree(t *testing.T) {
	s := newStream(t, time.Second)
	if s.c.Can() != (camera.Can{Move: true, Places: true}) || !s.c.Free(HandFor) || s.c.Frame(0.5) {
		t.Fatal("not ready")
	}
	_ = s.c.Move(t.Context(), 1, 0, time.Second)
	s.watch(0)
	if n, blurred := s.c.Turn(); blurred || n != 1 {
		t.Error("a camera that does not turn stays blurred")
	}
	if s.c.Free(HandFor) {
		t.Error("Doggofon takes the camera away from somebody")
	}
	s.now = s.now.Add(HandFor)
	if !s.c.Free(HandFor) {
		t.Error("never free again")
	}
}

func TestConnectsAgain(t *testing.T) {
	sim, opened := cameratest.NewSim(), 0
	broken := errors.New("broken")
	c := New(camera.Can{}, false, func(ctx context.Context) (camera.Control, error) {
		opened++
		if opened == 1 {
			return camera.Control{Presets: failing{sim, broken}}, nil
		}
		return camera.Control{Presets: sim}, nil
	})
	if list, err := c.Places(t.Context()); err != nil || len(list) != 2 || opened != 2 {
		t.Errorf("%v %v after %d connections", list, err, opened)
	}
	if err := c.Move(t.Context(), 1, 0, time.Second); !errors.Is(err, ErrCannot) || opened != 2 {
		t.Errorf("no motor: %v", err)
	}
}

type failing struct {
	*cameratest.Sim
	err error
}

func (f failing) List(context.Context) ([]camera.Preset, error) { return nil, f.err }
