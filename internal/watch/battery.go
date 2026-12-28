package watch

import (
	"time"

	"github.com/tyesty/doggofon/internal/store"
)

const (
	// batteryLow is when somebody should think of a cable.
	batteryLow = 20
	// batteryFine is when a warning may come again, so that a level around the limit tells once.
	batteryFine = 30
	// batteryAge is how long a level counts; devices send it once a minute.
	batteryAge = 3 * time.Minute
)

// Battery is the state of a device that films.
type Battery struct {
	// Level is in percent.
	Level    int  `json:"level"`
	Charging bool `json:"charging"`
	Low      bool `json:"low"`
	at       time.Time
}

// SetBattery keeps what a filming device says about itself.
func (h *Hub) SetBattery(id string, level int, charging bool, now time.Time) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	c := h.cameras[id]
	if c == nil {
		return store.ErrNotFound
	}
	c.battery = &Battery{level, charging, level <= batteryLow && !charging, now}
	return nil
}

// checkBattery tells people during a session, once, that a device that films needs a cable.
func (h *Hub) checkBattery(c *watched, now time.Time) {
	b := c.batteryNow(now)
	if h.session == nil || b == nil {
		return
	}
	switch {
	case b.Charging || b.Level >= batteryFine:
		c.flat = false
	case b.Low && !c.flat:
		c.flat = true
		if h.Notify != nil && h.wants(NoticeBattery) {
			h.Notify(Notice{Kind: NoticeBattery, Camera: c.Name, Session: h.session.ID, Level: b.Level})
		}
	}
}

// batteryNow is nil when the device has not said anything lately.
func (c *watched) batteryNow(now time.Time) *Battery {
	if c.battery == nil || now.Sub(c.battery.at) > batteryAge {
		return nil
	}
	return c.battery
}
