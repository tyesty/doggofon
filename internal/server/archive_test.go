package server

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestArchive(t *testing.T) {
	s, db := hosted(t)
	h := s.routes()
	call := func(method, path, body string) (int, string) {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		return w.Code, w.Body.String()
	}
	v, err := db.StartSession(time.Now().Add(-time.Hour), 0)
	if err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("/api/sessions/%d", v.ID)
	if code, _ := call("PUT", path+"/archive", `{"archived":true}`); code != 409 {
		t.Errorf("a running session was archived: %d", code)
	}
	if err := db.EndSession(v.ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := db.NameSession(v.ID, "Concert"); err != nil {
		t.Fatal(err)
	}
	if code, body := call("PUT", path+"/archive", `{"archived":true}`); code != 204 {
		t.Fatalf("%d %s", code, body)
	}
	if _, body := call("GET", "/api/sessions", ""); strings.TrimSpace(body) != "[]" {
		t.Errorf("still in the history: %s", body)
	}
	for _, p := range []string{"/api/sessions?archived", "/api/search?q=concert", path} {
		if _, body := call("GET", p, ""); !strings.Contains(body, `"archived":true`) {
			t.Errorf("%s: %s", p, body)
		}
	}
	if code, _ := call("PUT", path+"/archive", `{"archived":false}`); code != 204 {
		t.Error(code)
	}
	if _, body := call("GET", "/api/sessions", ""); !strings.Contains(body, "Concert") {
		t.Errorf("did not come back: %s", body)
	}
	if code, _ := call("PUT", "/api/sessions/999/archive", `{"archived":true}`); code != 404 {
		t.Errorf("unknown session: %d", code)
	}
}
