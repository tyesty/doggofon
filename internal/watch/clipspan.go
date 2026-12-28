package watch

import (
	"encoding/json"
	"errors"
	"log/slog"
	"time"
)

// ClipSpan is how many seconds a clip shows before and after what happened.
type ClipSpan struct {
	Before int `json:"before"`
	After  int `json:"after"`
}

const (
	settingClipSpan = "clip_span"
	// ClipSpanMax is the longest lead or tail in seconds.
	ClipSpanMax = 10
)

// ErrClipSpan means a value out of range.
var ErrClipSpan = errors.New("no such clip span")

// What happened just before is mostly the reason, so the lead is the longer one.
var defaultClipSpan = ClipSpan{Before: 3, After: 2}

func (s ClipSpan) valid() bool {
	return s.Before >= 0 && s.Before <= ClipSpanMax && s.After >= 0 && s.After <= ClipSpanMax
}

// around widens the time of an event.
func (s ClipSpan) around(start, end time.Time) (from, to time.Time) {
	return start.Add(-time.Duration(s.Before) * time.Second), end.Add(time.Duration(s.After) * time.Second)
}

// ClipSpan returns the chosen span; without a choice, or with an unreadable one, the default.
func (h *Hub) ClipSpan() ClipSpan {
	raw, err := h.db.Setting(settingClipSpan)
	if err != nil {
		slog.Error("clip span", "err", err)
	}
	var s ClipSpan
	if raw == "" || json.Unmarshal([]byte(raw), &s) != nil || !s.valid() {
		return defaultClipSpan
	}
	return s
}

// SetClipSpan changes the span for clips from now on.
func (h *Hub) SetClipSpan(s ClipSpan) error {
	if !s.valid() {
		return ErrClipSpan
	}
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return h.db.SetSetting(settingClipSpan, string(raw))
}
