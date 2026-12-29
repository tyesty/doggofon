package watch

import (
	"bytes"
	"path/filepath"
	"testing"
	"time"

	"github.com/tyesty/doggofon/internal/sound"
	"github.com/tyesty/doggofon/internal/store"
	"github.com/tyesty/doggofon/internal/vision"
)

// A camera that goes blind while the dog is alone is lost, one that was never on is not.
func TestLost(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "doggofon.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	h := NewHub(t.Context(), db, nil, "", t.TempDir(), nil)
	for _, id := range []string{"on", "off"} {
		h.cameras[id] = &watched{Camera: store.Camera{ID: id}, tracker: NewTracker(h.tuning)}
		h.order = append(h.order, id)
	}
	lost := func(want bool) {
		t.Helper()
		list, _ := h.Snapshot()
		if list[0].Lost != want || list[1].Lost {
			t.Errorf("lost: %v and %v, want %v and false", list[0].Lost, list[1].Lost, want)
		}
	}
	h.cameras["on"].counts = true
	lost(false) // nobody is alone
	h.session = &store.Session{ID: 1}
	lost(true)
	h.cameras["on"].tracker.Motion(time.Now(), 0)
	h.cameras["on"].tracker.Sound(time.Now(), sound.Result{Level: -60})
	lost(false)
}

func TestPicture(t *testing.T) {
	h := &Hub{cameras: map[string]*watched{"a": {latest: bytes.Repeat([]byte{9}, vision.FrameSize), latestAt: time.Now()}}}
	if raw, err := h.Picture("a"); err != nil || !bytes.HasPrefix(raw, []byte{0xff, 0xd8}) {
		t.Errorf("no picture: %v", err)
	}
	h.cameras["a"].latestAt = time.Now().Add(-time.Minute)
	for _, id := range []string{"a", "unknown"} {
		if raw, err := h.Picture(id); raw != nil || err != nil {
			t.Errorf("%s: %d bytes, %v", id, len(raw), err)
		}
	}
}
