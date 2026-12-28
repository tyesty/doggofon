package server

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tyesty/doggofon/internal/camera"
	"github.com/tyesty/doggofon/internal/store"
)

func TestRename(t *testing.T) {
	s, _ := hosted(t)
	s.hub.Kinds = camera.NewRegistry(camera.RTSP{})
	c := store.Camera{ID: "a", Name: "Hall", Kind: "rtsp"}
	if err := s.db.AddCamera(c); err != nil {
		t.Fatal(err)
	}
	s.hub.Add(c)
	for _, x := range []struct {
		id, body, want string
		code           int
	}{
		{"a", `{"name":"  Schlafzimmer für Bello "}`, "", 204},
		{"a", `{"name":" "}`, "name_required", 400},
		{"a", `{"name":"` + strings.Repeat("ü", 61) + `"}`, "name_required", 400},
		{"x", `{"name":"y"}`, "not_found", 404},
	} {
		w := httptest.NewRecorder()
		s.routes().ServeHTTP(w, httptest.NewRequest("PUT", "/api/cameras/"+x.id, strings.NewReader(x.body)))
		if w.Code != x.code || !strings.Contains(w.Body.String(), x.want) {
			t.Errorf("%s: %d %s", x.body, w.Code, w.Body)
		}
	}
	const name = "Schlafzimmer für Bello"
	if list, _ := s.hub.Snapshot(); list[0].Name != name {
		t.Errorf("live: %q", list[0].Name)
	}
	if list, _ := s.db.Cameras(); list[0].Name != name {
		t.Errorf("stored: %q", list[0].Name)
	}
}
