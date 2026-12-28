package watch

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/tyesty/doggofon/internal/store"
)

func TestBatteryNotice(t *testing.T) {
	var told []int
	h := &Hub{cameras: map[string]*watched{"a": {}}, rules: defaultRules()}
	h.Notify = func(n Notice) {
		if n.Kind != NoticeBattery || n.Session != 7 {
			t.Errorf("%+v", n)
		}
		told = append(told, n.Level)
	}
	now := time.Now()
	at := func(level int, charging bool) {
		now = now.Add(time.Minute)
		if err := h.SetBattery("a", level, charging, now); err != nil {
			t.Fatal(err)
		}
		h.checkBattery(h.cameras["a"], now)
		h.checkBattery(h.cameras["a"], now.Add(time.Second))
	}
	at(15, false) // somebody is at home
	h.session = &store.Session{ID: 7}
	at(15, false)
	at(14, false)
	at(21, false)
	at(20, false) // around the limit
	at(20, true)
	at(19, false) // unplugged again
	h.checkBattery(h.cameras["a"], now.Add(time.Hour))
	for i := range h.rules {
		if h.rules[i].Kind == NoticeBattery {
			h.rules[i].Value = ReactOff
		}
	}
	at(50, false)
	at(10, false)
	if !slices.Equal(told, []int{15, 19}) {
		t.Errorf("told at %v", told)
	}
}

func TestBattery(t *testing.T) {
	h := &Hub{cameras: map[string]*watched{"a": {}}}
	now := time.Now()
	if err := h.SetBattery("gone", 50, false, now); !errors.Is(err, store.ErrNotFound) {
		t.Error(err)
	}
	c := h.cameras["a"]
	if c.batteryNow(now) != nil {
		t.Error("a level nobody sent")
	}
	for _, v := range []struct {
		level         int
		charging, low bool
	}{{21, false, false}, {20, false, true}, {5, true, false}} {
		if err := h.SetBattery("a", v.level, v.charging, now); err != nil {
			t.Fatal(err)
		}
		if b := c.batteryNow(now.Add(2 * time.Minute)); b == nil || b.Level != v.level || b.Charging != v.charging || b.Low != v.low {
			t.Errorf("%+v: %+v", v, b)
		}
	}
	if c.batteryNow(now.Add(4*time.Minute)) != nil {
		t.Error("an old level is still shown")
	}
}
