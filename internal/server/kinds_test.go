package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tyesty/doggofon/internal/camera"
)

// door is a kind of camera that needs more than an address.
type door struct{ camera.RTSP }

func (door) Info() camera.Info {
	return camera.Info{Kind: "door", Icon: camera.IconCamera, Fields: []camera.Field{{Key: "host", Type: camera.Text}, {Key: "password", Type: camera.Secret}}}
}

func (door) Check(_ context.Context, c camera.Config) (camera.Config, error) {
	if c["password"] == "mail" {
		return nil, camera.Ask("code")
	}
	switch {
	case c["password"] == "broken":
		return nil, errors.New("no answer")
	case c["password"] != "right":
		return nil, camera.Invalid("bad_login")
	}
	return camera.Config{"host": c["host"], "password": c["password"]}, nil
}

func (door) Source(c camera.Config) (camera.Source, error) {
	return camera.Source{RTSP: "rtsp://" + c["host"]}, nil
}

func TestANewKindNeedsOnlyItsDriver(t *testing.T) {
	s, db := hosted(t)
	s.opt.Cameras = camera.NewRegistry(camera.Phone{}, door{}, camera.File{})
	call := func(method, path, body string) (int, string) {
		r := httptest.NewRequest(method, "/api"+path, strings.NewReader(body))
		r.Header.Set("Accept-Language", "de")
		w := httptest.NewRecorder()
		s.routes().ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	_, body := call("GET", "/setup", "")
	var setup struct{ Kinds []kindJSON }
	if err := json.Unmarshal([]byte(body), &setup); err != nil {
		t.Fatal(err)
	}
	if k := setup.Kinds; len(k) != 2 || k[0].Name != "iPhone, iPad oder Mac" || !k[0].Publishes || len(k[1].Fields) != 2 || k[1].Fields[1].Type != camera.Secret {
		t.Errorf("%+v", k)
	}
	for _, c := range []struct {
		body, want string
		code       int
	}{
		{`{"name":"Tür","kind":"door","config":{"host":"cam","password":"wrong"}}`, "bad_login", 400},
		{`{"name":"Tür","kind":"door","config":{"host":"cam","password":"broken"}}`, "", 500},
		{`{"name":"Tür","kind":"door","config":{"host":"cam","password":"mail"}}`, `{"ask":"code"}`, 200},
		{`{"name":"Tür","kind":"fax"}`, "bad_kind", 400},
		{`{"name":"Film","kind":"file","config":{"url":"/etc/passwd"}}`, "bad_kind", 400},
		{`{"name":"","kind":"browser"}`, "name_required", 400},
	} {
		if code, body := call("POST", "/cameras", c.body); code != c.code || !strings.Contains(body, c.want) {
			t.Errorf("%s: %d %s", c.body, code, body)
		}
	}
	if list, err := db.Cameras(); err != nil || len(list) != 0 {
		t.Errorf("a refused camera was kept: %v %v", list, err)
	}
}
