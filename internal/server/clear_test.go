package server

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/tyesty/doggofon/internal/store"
)

func TestDeleteAllRecordings(t *testing.T) {
	s, db := hosted(t)
	del := func() int {
		w := httptest.NewRecorder()
		s.adminsOnly(s.routes()).ServeHTTP(w, httptest.NewRequest("DELETE", "/api/sessions", nil))
		return w.Code
	}
	if code := del(); code != 403 {
		t.Fatalf("without an admin: %d", code)
	}
	s.opt.Auth = nil
	if code := del(); code != 204 {
		t.Errorf("with nothing recorded: %d", code)
	}
	var event int64
	for range 2 {
		v, err := db.StartSession(time.Now(), 0)
		if err != nil {
			t.Fatal(err)
		}
		if event, err = db.AddEvent(store.Event{SessionID: v.ID, Kind: "bark", Start: time.Now(), End: time.Now()}); err != nil {
			t.Fatal(err)
		}
		if err := db.EndSession(v.ID, time.Now()); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(s.hub.ClipDir(v.ID), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(s.hub.ClipPath(v.ID, event), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	other := filepath.Join(s.hub.ClipRoot(), "lost+found")
	if err := os.Mkdir(other, 0o700); err != nil {
		t.Fatal(err)
	}
	if code := del(); code != 204 {
		t.Fatal(code)
	}
	if list, _ := os.ReadDir(s.hub.ClipRoot()); len(list) != 1 || list[0].Name() != "lost+found" {
		t.Errorf("left: %v", list)
	}
	if err := db.SetClip(event); err != store.ErrNotFound {
		t.Errorf("the event is still there: %v", err)
	}
}
