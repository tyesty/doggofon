package server

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tyesty/doggofon/internal/camera"
	"github.com/tyesty/doggofon/internal/store"
)

// thrower gives treats until it is empty.
type thrower struct {
	camera.RTSP
	left *int
}

func (thrower) Info() camera.Info { return camera.Info{Kind: "thrower"} }
func (t thrower) Treat(ctx context.Context, _ camera.Camera) error {
	*t.left--
	if *t.left < 0 {
		return camera.ErrUnsure
	}
	return ctx.Err()
}

func TestTreat(t *testing.T) {
	s, _ := hosted(t)
	left := 1
	s.hub.Kinds = camera.NewRegistry(thrower{left: &left}, camera.RTSP{})
	s.hub.Add(store.Camera{ID: "a", Name: "A", Kind: "thrower"})
	s.hub.Add(store.Camera{ID: "e", Name: "E", Kind: "thrower"})
	s.hub.Add(store.Camera{ID: "b", Name: "B", Kind: "rtsp"})
	call := func(id string) (int, string) {
		gone, cancel := context.WithCancel(t.Context())
		cancel() // whoever asked has already left
		w := httptest.NewRecorder()
		s.routes().ServeHTTP(w, httptest.NewRequestWithContext(gone, "POST", "/api/cameras/"+id+"/treat", nil))
		return w.Code, w.Body.String()
	}
	for _, c := range []struct {
		id, want string
		code     int
	}{{"a", "", 204}, {"a", "treat_soon", 429}, {"e", "treat_unsure", 502}, {"e", "treat_soon", 429}, {"b", "no_treat", 409}, {"x", "not_found", 404}} {
		if code, body := call(c.id); code != c.code || !strings.Contains(body, c.want) {
			t.Errorf("%s: %d %s", c.id, code, body)
		}
	}
	if left != -1 {
		t.Errorf("%d treats left: one was tried twice", left)
	}
	list, _ := s.hub.Snapshot()
	if !list[0].Treat || list[2].Treat {
		t.Errorf("%+v", list)
	}
}
