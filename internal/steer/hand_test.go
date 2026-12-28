package steer

import (
	"context"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/tyesty/doggofon/internal/camera"
)

// motor writes down when it was told to turn and to stop.
type motor struct {
	begin time.Time
	log   []string
}

func (m *motor) Move(_ context.Context, pan, _ float64, _ time.Duration) error {
	m.note(map[bool]string{true: "right", false: "left"}[pan > 0])
	return nil
}
func (m *motor) Stop(context.Context) error { m.note("stop"); return nil }
func (m *motor) note(s string)              { m.log = append(m.log, s+" "+time.Since(m.begin).String()) }

func TestATapIsAStep(t *testing.T) {
	const d = 1200 * time.Millisecond
	for name, v := range map[string]struct {
		do   func(ctx context.Context, c *Camera)
		want []string
	}{
		"tapped": {func(ctx context.Context, c *Camera) {
			_ = c.Move(ctx, 1, 0, d)
			time.Sleep(50 * time.Millisecond)
			_ = c.Stop(ctx)
		}, []string{"right 0s", "stop 600ms"}},
		"held": {func(ctx context.Context, c *Camera) {
			_ = c.Move(ctx, 1, 0, d)
			time.Sleep(500 * time.Millisecond)
			_ = c.Move(ctx, 1, 0, d)
			time.Sleep(200 * time.Millisecond)
			_ = c.Stop(ctx)
		}, []string{"right 0s", "right 500ms", "stop 700ms"}},
		"another one meanwhile": {func(ctx context.Context, c *Camera) {
			_ = c.Move(ctx, 1, 0, d)
			go func() { _ = c.Stop(ctx) }()
			time.Sleep(100 * time.Millisecond)
			_ = c.Move(ctx, -1, 0, d)
			time.Sleep(time.Second)
			_ = c.Stop(ctx)
		}, []string{"right 0s", "left 100ms", "stop 1.1s"}},
		"after one without a stop": {func(ctx context.Context, c *Camera) {
			_ = c.Move(ctx, 1, 0, d)
			time.Sleep(5 * time.Second)
			_ = c.Move(ctx, 1, 0, d)
			_ = c.Stop(ctx)
		}, []string{"right 0s", "right 5s", "stop 5.6s"}},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				m := &motor{begin: time.Now()}
				c := New(camera.Can{Move: true}, true, func(context.Context) (camera.Control, error) { return camera.Control{Move: m}, nil })
				v.do(t.Context(), c)
				synctest.Wait()
				if !slices.Equal(m.log, v.want) {
					t.Errorf("%q instead of %q", m.log, v.want)
				}
			})
		})
	}
}
