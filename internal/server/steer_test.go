package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tyesty/doggofon/internal/camera"
	"github.com/tyesty/doggofon/internal/camera/cameratest"
	"github.com/tyesty/doggofon/internal/media"
	"github.com/tyesty/doggofon/internal/store"
	"github.com/tyesty/doggofon/internal/watch"
)

func TestSteer(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "doggofon.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithCancel(t.Context())
	sim := cameratest.NewSim()
	kinds := camera.NewRegistry(sim, camera.Phone{}, camera.NewC230())
	hub := watch.NewHub(ctx, db, nil, "/usr/bin/false", t.TempDir(), func(string) string { return "" })
	hub.Kinds = kinds
	defer hub.Wait()
	defer cancel()
	hub.Add(store.Camera{ID: "a", Name: "Living room", Kind: "rtsp"})
	hub.Add(store.Camera{ID: "b", Name: "Phone", Kind: "browser"})
	// Nobody answers there: a camera that is switched off can still be turned once it is back.
	hub.Add(store.Camera{ID: "off", Name: "Hall", Kind: "tapo_c230", Config: camera.Config{"host": "127.0.0.1:1", "stream": "rtsp://127.0.0.1:1/a"}})
	m, err := media.New(media.Options{Cameras: kinds})
	if err != nil {
		t.Fatal(err)
	}
	s := New(Options{Cameras: kinds}, hub, db, m)
	call := func(method, path, body string) (int, string) {
		r := httptest.NewRequest(method, "http://localhost"+path, strings.NewReader(body))
		w := httptest.NewRecorder()
		s.routes().ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	steering := func(id string) *watch.Steering {
		for _, c := range s.state("en").Cameras {
			if c.ID == id {
				return c.Steer
			}
		}
		return nil
	}
	if v := steering("off"); v == nil || !v.Places {
		t.Errorf("a camera that is switched off: %+v", v)
	}
	if v := steering("a"); v == nil || *v != (watch.Steering{Places: true}) || steering("b") != nil {
		t.Fatalf("%+v %+v", v, steering("b"))
	}
	for _, c := range []struct {
		method, path, body string
		want               int
	}{
		{"POST", "a/move", `{"pan":1}`, 204}, {"POST", "a/move", `{"pan":0,"tilt":0}`, 400}, {"POST", "a/move", `{"pan":2}`, 400}, {"POST", "a/move", `x`, 400},
		{"POST", "a/stop", ``, 204}, {"POST", "b/move", `{"pan":1}`, 409}, {"POST", "c/move", `{"pan":1}`, 404},
		{"POST", "a/places", `{"name":" Basket "}`, 204}, {"POST", "a/places", `{"name":" "}`, 400}, {"POST", "a/places", `{"name":"` + strings.Repeat("x", 31) + `"}`, 400},
		{"POST", "a/places/2/go", ``, 204}, {"DELETE", "a/places/2", ``, 204}, {"PUT", "a/follow", `{}`, 400}, {"PUT", "a/follow", `{"on":true}`, 204}, {"PUT", "b/follow", `{"on":true}`, 409},
	} {
		if code, body := call(c.method, "/api/cameras/"+c.path, c.body); code != c.want {
			t.Errorf("%s %s %s: %d %s", c.method, c.path, c.body, code, body)
		}
	}
	_, body := call("GET", "/api/cameras/a/places", "")
	var list []struct{ ID, Name string }
	if err := json.Unmarshal([]byte(body), &list); err != nil || len(list) != 2 || list[1].Name != "Basket" {
		t.Error(body, err)
	}
	if code, _ := call("PUT", "/api/cameras/a/test", `{"on":true}`); code != 204 || steering("a").TestUntil == nil {
		t.Error("no test")
	}
	if code, _ := call("PUT", "/api/cameras/a/test", `{"on":false}`); code != 204 || steering("a").TestUntil != nil {
		t.Error("the test does not end")
	}
	if v := steering("a"); !v.Follow {
		t.Error("does not follow")
	}
	if v, _ := db.Setting("follow.a"); v != "1" {
		t.Error("forgotten after a restart")
	}
	if code, _ := call("POST", "/api/cameras/a/places/77/go", ""); code == http.StatusNoContent {
		t.Error("went to a place that does not exist")
	}
}
