package server

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/tyesty/doggofon/internal/store"
	"github.com/tyesty/doggofon/internal/watch"
)

func TestSeveralCamerasMakeOneEvent(t *testing.T) {
	s, db := hosted(t)
	start := time.Now().Add(-2 * time.Hour).Truncate(time.Second)
	v, err := db.StartSession(start, 0)
	if err != nil {
		t.Fatal(err)
	}
	var ids []int64
	for i, kind := range []string{"bark", "bark", "howl"} {
		from := start.Add(36*time.Minute + time.Duration(i)*time.Second)
		id, err := db.AddEvent(store.Event{SessionID: v.ID, CameraID: string(rune('a' + i)), Kind: kind, Start: from, End: from.Add(2 * time.Second), Hits: 3 - i, Peak: -20 - float64(i)})
		if err != nil {
			t.Fatal(err)
		}
		if err := db.SetClip(id); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	if err := db.EndSession(v.ID, start.Add(90*time.Minute)); err != nil {
		t.Fatal(err)
	}
	// Labelling any of the recordings labels the event, once.
	if code, body := ask(s, "PUT", fmt.Sprintf("/api/events/%d/labels", ids[2]), []byte(`{"labels":["Post"]}`)); code != 200 {
		t.Fatal(code, body)
	}
	if l, _ := db.Labels(); len(l) != 1 || l[0].Count != 1 {
		t.Errorf("%+v", l)
	}
	_, body := ask(s, "GET", fmt.Sprintf("/api/sessions/%d", v.ID), nil)
	var out struct {
		Summary watch.Summary
		Events  []eventJSON
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil || len(out.Events) != 1 {
		t.Fatal(err, body)
	}
	e := out.Events[0]
	if e.ID != ids[0] || e.Name != "Bellt, heult" || len(e.Views) != 3 || len(e.Parts) != 3 || len(e.Labels) != 1 || out.Summary.Sounds.Episodes != 1 || out.Summary.Settled != 0 {
		t.Errorf("%+v %+v", e, out.Summary)
	}
	if _, body := ask(s, "GET", "/api/search?q=heult", nil); strings.Count(body, `"sessionName"`) != 1 {
		t.Error(body)
	}
	if text, err := s.callTool("session", mcpArgs{ID: v.ID}); err != nil || !strings.Contains(text, "barks and howls") {
		t.Error(err, text)
	}
}

func TestOneDeviceOneMessage(t *testing.T) {
	_, db := hosted(t)
	if err := (store.Signins{Store: db}).CreateSession("me", []byte("x"), time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	for _, d := range []store.Device{{Token: "old"}, {Token: "live", Kind: "activity"}, {Token: "new"}, {Token: "new"}} {
		if err := db.SetDevice(d, "me"); err != nil {
			t.Fatal(err)
		}
	}
	if l, err := db.Devices(""); err != nil || len(l) != 1 || l[0].Token != "new" || l[0].Signin != "me" {
		t.Errorf("%v %+v", err, l)
	}
	if l, _ := db.Devices("activity"); len(l) != 1 {
		t.Errorf("%+v", l)
	}
	if m := notice(watch.Notice{Kind: "howl", Camera: "a"}, "de"); m.Collapse != "dog" {
		t.Errorf("%+v", m)
	}
}
