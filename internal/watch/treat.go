package watch

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/tyesty/doggofon/internal/camera"
	"github.com/tyesty/doggofon/internal/store"
)

// ErrNoTreat means that a camera has no treats.
var ErrNoTreat = errors.New("this camera gives no treats")

// ErrTreatSoon means that a treat was given just before, perhaps by somebody else.
var ErrTreatSoon = errors.New("there was a treat just before")

const treatPause = 5 * time.Second

// Treat has a camera give the dog one treat.
func (h *Hub) Treat(ctx context.Context, id string) error {
	h.mu.Lock()
	c, name := h.cameras[id], ""
	err := error(nil)
	switch now := time.Now(); {
	case c == nil:
		err = store.ErrNotFound
	case c.treater == nil:
		err = ErrNoTreat
	case now.Sub(c.treated) < treatPause:
		err = ErrTreatSoon
	default:
		c.treated, name = now, c.Name
	}
	h.mu.Unlock()
	if err != nil {
		return err
	}
	err = c.treater.Treat(ctx, camera.Camera{ID: c.ID, Config: c.Config})
	slog.Info("treat", "camera", name, "err", err)
	return err
}
