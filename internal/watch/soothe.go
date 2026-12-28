package watch

import (
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/tyesty/doggofon/internal/store"
)

// ErrNoSpeaker means that no camera can play anything right now.
var ErrNoSpeaker = errors.New("no camera with a speaker")

const settingSoothe = "soothe"

const (
	// sootheAfter leaves out a single bark: the dog has to go on for this long.
	sootheAfter = 5 * time.Second
	// soothePause and sootheMost keep Doggofon from talking to the dog all day; what does not help
	// after a few times will not help later.
	soothePause = 3 * time.Minute
	sootheMost  = 5
)

// Soothe is what people chose about calming the dog.
type Soothe struct {
	// Auto plays the voice by itself when the dog goes on barking or whining.
	Auto bool `json:"auto"`
	// Voice is the recording that is played.
	Voice int64 `json:"voice"`
}

type soothing struct {
	soothe    Soothe
	soothed   int
	soothedAt time.Time
	// quietUntil is when the last recording is over.
	quietUntil time.Time
}

func (h *Hub) loadSoothe() error {
	raw, err := h.db.Setting(settingSoothe)
	if err != nil || raw == "" {
		return err
	}
	return json.Unmarshal([]byte(raw), &h.soothe)
}

// Soothe returns what was chosen.
func (h *Hub) Soothe() Soothe {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.soothe
}

// SetSoothe stores a choice.
func (h *Hub) SetSoothe(v Soothe) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if err := h.db.SetSetting(settingSoothe, string(raw)); err != nil {
		return err
	}
	h.soothe = v
	return nil
}

// Speaker registers a device that plays what is sent to a camera; the channel delivers the ids
// of the recordings. Call the function when the device is gone.
func (h *Hub) Speaker(id string) (<-chan int64, func(), error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	c := h.cameras[id]
	if c == nil {
		return nil, nil, store.ErrNotFound
	}
	ch := make(chan int64, 1)
	c.speakers[ch] = true
	return ch, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		delete(c.speakers, ch)
	}, nil
}

// Called is the recording that a camera was last asked to play, 0 for none.
func (h *Hub) Called(id string) int64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	if c := h.cameras[id]; c != nil {
		return c.called
	}
	return 0
}

// Play plays a recording on one camera, or on all of them for "".
func (h *Hub) Play(camera string, voice int64) error {
	list, err := h.db.Voices()
	if err != nil {
		return err
	}
	for _, v := range list {
		if v.ID == voice {
			h.mu.Lock()
			defer h.mu.Unlock()
			return h.play(camera, v, time.Now())
		}
	}
	return store.ErrNotFound
}

func (h *Hub) play(camera string, v store.Voice, now time.Time) error {
	played := false
	for id, c := range h.cameras {
		if camera != "" && id != camera {
			continue
		}
		sent := false
		for ch := range c.speakers {
			select {
			case ch <- v.ID:
				sent = true
			default: // still busy with the one before
			}
		}
		if !sent {
			continue
		}
		played, c.called = true, v.ID
		if h.session != nil {
			if _, err := h.db.AddEvent(store.Event{SessionID: h.session.ID, CameraID: id, Kind: KindVoice, Start: now, End: now.Add(v.Length)}); err != nil {
				slog.Error("event", "err", err)
			}
		}
	}
	if !played {
		return ErrNoSpeaker
	}
	h.quietUntil = now.Add(v.Length + 3*time.Second)
	return nil
}

// autoSoothe plays the chosen voice when the dog does not stop by itself.
func (h *Hub) autoSoothe(now time.Time) {
	if h.session == nil || !h.soothe.Auto || h.soothed >= sootheMost || now.Sub(h.soothedAt) < soothePause {
		return
	}
	upset := false
	for _, c := range h.cameras {
		for _, e := range c.tracker.Open() {
			upset = upset || e.dog() && e.End.Sub(e.Start) >= sootheAfter && now.Sub(e.End) < sootheAfter
		}
	}
	if !upset {
		return
	}
	list, err := h.db.Voices()
	if err != nil {
		slog.Error("voices", "err", err)
		return
	}
	for _, v := range list {
		if v.ID != h.soothe.Voice {
			continue
		}
		if err := h.play("", v, now); err != nil {
			if !errors.Is(err, ErrNoSpeaker) { // it is tried again every second
				slog.Warn("soothe", "err", err)
			}
			return
		}
		h.soothed, h.soothedAt = h.soothed+1, now
	}
}
