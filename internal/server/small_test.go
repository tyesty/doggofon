package server

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/tyesty/doggofon/internal/store"
	"github.com/tyesty/doggofon/internal/watch"
)

func TestSmallMovementsAreNotListed(t *testing.T) {
	s, db := hosted(t)
	start := time.Now().Add(-time.Hour)
	v, err := db.StartSession(start, 0)
	if err != nil {
		t.Fatal(err)
	}
	add := func(kind string, dog, clip bool, minute int) {
		at := start.Add(time.Duration(minute) * time.Minute)
		id, err := db.AddEvent(store.Event{SessionID: v.ID, CameraID: "a", Kind: kind, Start: at, End: at.Add(5 * time.Second)})
		if err == nil {
			err = db.UpdateEvent(store.Event{ID: id, Kind: kind, End: at.Add(5 * time.Second), Dog: dog})
		}
		if err == nil && clip {
			err = db.SetClip(id)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	add(watch.KindMoving, false, false, 1) // unclear
	add(watch.KindMoving, false, true, 2)  // unclear, recorded by an older version
	add(watch.KindMoving, true, false, 3)
	add(watch.KindTurn, false, false, 4)
	add(watch.KindTurn, false, false, 5)
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/api/sessions/1", nil)
	r.SetPathValue("id", "1")
	s.session(w, r)
	var got struct {
		Events []struct{ Kind string }
		Others []struct {
			Name  string
			Count int
		}
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err, w.Body)
	}
	if len(got.Events) != 2 || len(got.Others) != 1 || got.Others[0].Count != 2 {
		t.Errorf("%+v", got)
	}
}
