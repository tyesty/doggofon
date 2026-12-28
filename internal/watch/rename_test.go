package watch

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/tyesty/doggofon/internal/store"
)

func TestRenameDuringASession(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "doggofon.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	h := NewHub(context.Background(), db, nil, "", t.TempDir(), func(string) string { return "" })
	c := store.Camera{ID: "a", Name: "Hall", Kind: "rtsp"}
	if err := db.AddCamera(c); err != nil {
		t.Fatal(err)
	}
	h.cameras["a"] = &watched{Camera: c}
	before, _ := db.StartSession(at(0), 0)
	running, _ := db.StartSession(at(100), 0)
	for _, s := range []store.Session{before, running} {
		if err := db.SessionCamera(s.ID, c); err != nil {
			t.Fatal(err)
		}
	}
	h.session = &running
	if err := h.Rename("a", "Bedroom"); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[int64]string{before.ID: "Hall", running.ID: "Bedroom"} {
		if names, _ := db.SessionCameras(id); names["a"] != want {
			t.Errorf("session %d: %q", id, names["a"])
		}
	}
}
