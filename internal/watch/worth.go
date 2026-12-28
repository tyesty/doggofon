package watch

import (
	"log/slog"
	"slices"

	"github.com/tyesty/doggofon/internal/sound"
	"github.com/tyesty/doggofon/internal/store"
)

// worthClip decides whether a camera's recording of an event is kept. Every camera in the home
// hears a howl, but most of them only show an empty room.
func (h *Hub) worthClip(ev store.Event) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, c := range h.cameras {
		for _, e := range c.tracker.Open() {
			h.update(c, e) // what is still going on counts as it is now
		}
	}
	all, err := h.db.Events(ev.SessionID)
	if err != nil {
		slog.Error("clip", "err", err)
		return true
	}
	all = slices.DeleteFunc(all, func(e store.Event) bool {
		if e.ID == ev.ID {
			return false
		}
		// Somebody else can only take over when that recording is kept as well.
		todo := h.reaction(e.Kind)
		return h.passed[e.ID] || boutKey(e.Kind) != "" && todo != ReactRecord && todo != ReactNotify
	})
	if shows(ev.ID, all) {
		return true
	}
	if h.passed == nil {
		h.passed = map[int64]bool{}
	}
	h.passed[ev.ID] = true
	return false
}

// shows tells whether the camera of an event is one of those worth watching among all that heard
// the same: each one that shows the dog, or else the one where it probably is.
func shows(id int64, all []store.Event) bool {
	i := slices.IndexFunc(all, func(e store.Event) bool { return e.ID == id })
	if i < 0 {
		return true
	}
	ev := all[i]
	key := boutKey(ev.Kind)
	if key == "" {
		return true // movement: each camera sees something else
	}
	meanwhile := func(e store.Event) bool { return !e.Start.After(ev.End) && !e.End.Before(ev.Start) }
	var same []store.Event
	dark := false
	for _, e := range all {
		if boutKey(e.Kind) != key || !meanwhile(e) {
			continue
		}
		blind := slices.ContainsFunc(all, func(g store.Event) bool {
			return g.Kind == KindNoPicture && g.CameraID == e.CameraID && !g.Start.After(e.End) && !g.End.Before(e.Start)
		})
		if blind {
			dark = dark || e.ID == ev.ID
			continue
		}
		e.Clip = false // only what they show counts here, not what was cut first
		same = append(same, e)
	}
	if dark {
		return len(same) == 0 // at least the sound
	}
	if !sound.IsDog(ev.Kind) {
		return !slices.ContainsFunc(same, func(e store.Event) bool { return e.CameraID != ev.CameraID && e.Peak > ev.Peak })
	}
	if ev.Seen > 0 {
		return true
	}
	if slices.ContainsFunc(same, func(e store.Event) bool { return e.Seen > 0 }) {
		return false
	}
	return viewsOf(same, ev.End, all)[0].CameraID == ev.CameraID
}
