package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tyesty/doggofon/internal/store"
)

func TestLabelsNamesAndSearch(t *testing.T) {
	s, db := hosted(t)
	h := s.routes()
	call := func(method, path, body string) (int, string) {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Accept-Language", "de")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	start := time.Now().Add(-time.Hour)
	add := func(session int64, kind string, after time.Duration) int64 {
		id, err := db.AddEvent(store.Event{SessionID: session, CameraID: "a", Kind: kind, Dog: kind == "moving", Start: start.Add(after), End: start.Add(after + time.Second)})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	one, _ := db.StartSession(start, 0)
	two, _ := db.StartSession(start.Add(30*time.Minute), 0)
	bark := add(one.ID, "bark", time.Minute)
	add(one.ID, "moving", 2*time.Minute)
	add(one.ID, "no_sound", 3*time.Minute)
	late := add(two.ID, "bark", 31*time.Minute)
	path := func(id int64) string { return "/api/events/" + string(rune('0'+id)) + "/labels" }

	if code, body := call("PUT", path(bark), `{"labels":["  Briefträger ","briefträger",""]}`); code != 200 || body != `{"labels":["Briefträger"]}`+"\n" {
		t.Fatalf("%d %s", code, body)
	}
	if _, body := call("PUT", path(late), `{"labels":["BRIEFTRÄGER","Gewitter"]}`); body != `{"labels":["Briefträger","Gewitter"]}`+"\n" {
		t.Errorf("another spelling became another label: %s", body)
	}
	if code, _ := call("PUT", path(bark), `{"labels":["`+strings.Repeat("x", 31)+`"]}`); code != http.StatusBadRequest {
		t.Errorf("too long: %d", code)
	}
	if code, _ := call("PUT", "/api/events/99/labels", `{"labels":["x"]}`); code != http.StatusNotFound {
		t.Errorf("no event: %d", code)
	}
	if code, _ := call("PUT", "/api/sessions/1", `{"name":" Konzert "}`); code != http.StatusNoContent {
		t.Errorf("name: %d", code)
	}
	if code, _ := call("PUT", "/api/sessions/99", `{"name":"x"}`); code != http.StatusNotFound {
		t.Errorf("no session: %d", code)
	}
	for query, want := range map[string][2]int{ // sessions, events
		"q=konzert": {1, 0}, "q=konzert+bellt": {0, 1}, "q=bellt": {0, 2}, "q=brieftr%C3%A4ger": {0, 2}, "q=GEWITTER": {0, 1}, "q=herum": {0, 1},
		"label=Briefträger": {0, 2}, "label=Briefträger&q=konzert": {0, 1}, "label=Briefträger&q=nichts": {0, 0}, "q=": {0, 0}, "q=no_sound": {0, 0},
	} {
		var out struct {
			Sessions []struct{ Name string }
			Events   []struct{ SessionName string }
		}
		code, body := call("GET", "/api/search?"+query, "")
		if err := json.Unmarshal([]byte(body), &out); err != nil || code != 200 || len(out.Sessions) != want[0] || len(out.Events) != want[1] {
			t.Errorf("%s: %d %s", query, code, body)
		}
	}
	if _, body := call("GET", "/api/labels", ""); body != `[{"name":"Briefträger","count":2},{"name":"Gewitter","count":1}]`+"\n" {
		t.Errorf("%s", body)
	}
	if out, err := s.callTool("search", mcpArgs{Query: "konzert barks"}); err != nil || !strings.Contains(out, `labels "Briefträger"`) {
		t.Errorf("%v %s", err, out)
	}
	if out, err := s.callTool("label_event", mcpArgs{ID: bark, Label: "Klingel"}); err != nil || !strings.Contains(out, `"Briefträger" "Klingel"`) {
		t.Errorf("%v %s", err, out)
	}
	if out, err := s.callTool("name_session", mcpArgs{Name: "Kino"}); err != nil || !strings.Contains(out, "Session 2") {
		t.Errorf("%v %s", err, out)
	}
	if err := db.DeleteSession(two.ID); err != nil {
		t.Fatal(err)
	}
	if list, _ := db.Labels(); len(list) != 2 || list[0].Count != 1 {
		t.Errorf("labels of a deleted session stay: %v", list)
	}
}
