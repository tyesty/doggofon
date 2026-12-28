package server

import (
	"os"
	"testing"
	"time"

	"github.com/tyesty/doggofon/internal/store"
)

func TestDetailsOfASession(t *testing.T) {
	s, db := hosted(t)
	s.hub.KeepClips = 24 * time.Hour
	start := time.Now().Add(-time.Hour).Truncate(time.Second)
	v, err := db.StartSession(start, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []store.Camera{{ID: "b", Name: "Phone", Kind: "browser"}, {ID: "a", Name: "Hall", Kind: "rtsp"}} {
		if err := db.SessionCamera(v.ID, c); err != nil {
			t.Fatal(err)
		}
	}
	at := func(m int) time.Time { return start.Add(time.Duration(m) * time.Minute) }
	var ids []int64
	for _, e := range []store.Event{
		{CameraID: "a", Kind: "no_picture", Start: at(10), End: at(16)}, {CameraID: "a", Kind: "no_sound", Start: at(13), End: at(16)},
		{CameraID: "b", Kind: "bark", Start: at(20), End: at(21)}, {CameraID: "b", Kind: "whine", Start: at(30), End: at(31)},
	} {
		e.SessionID = v.ID
		id, err := db.AddEvent(e)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	if err := os.MkdirAll(s.hub.ClipDir(v.ID), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, id := range ids[2:] {
		if err := os.WriteFile(s.hub.ClipPath(v.ID, id), make([]byte, 500), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := db.SetClip(id); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.EndSession(v.ID, at(60)); err != nil {
		t.Fatal(err)
	}
	v, events, err := load(db, v.ID)
	if err != nil {
		t.Fatal(err)
	}
	d, err := s.details(v, events, "de")
	if err != nil {
		t.Fatal(err)
	}
	// Overlapping gaps count once.
	if len(d.Cameras) != 2 || d.Cameras[0] != (cameraPart{"a", "Hall", "rtsp", "Netzwerkkamera", "camera", 90, 360, 0}) || d.Cameras[1] != (cameraPart{"b", "Phone", "browser", "iPhone, iPad oder Mac", "phone", 100, 0, 2}) {
		t.Errorf("%+v", d.Cameras)
	}
	if d.Clips != 2 || d.Bytes != 1000 || d.Kept != 0 || d.Until == nil || !d.Until.Equal(at(60).Add(24*time.Hour)) {
		t.Errorf("%+v", d)
	}
	for i := range events {
		events[i].Labels = []string{"Postman"}
	}
	if d, _ = s.details(v, events, "de"); d.Kept != 2 || d.Until != nil {
		t.Errorf("labelled clips stay: %+v", d)
	}
}
