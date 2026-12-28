package server

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/tyesty/doggofon/internal/watch"
)

func TestStatesPage(t *testing.T) {
	s, _ := hosted(t)
	if err := s.hub.Start(); err != nil {
		t.Fatal(err)
	}
	code, body := ask(s, "GET", "/api/states", nil)
	var got statesJSON
	if err := json.Unmarshal([]byte(body), &got); code != 200 || err != nil {
		t.Fatalf("%d %v %s", code, err, body)
	}
	if got.Profile != watch.ProfileBalanced || len(got.Profiles) != 4 || len(got.Own) != 0 {
		t.Errorf("%+v", got)
	}
	// Everything has a name, also what is added later.
	for _, p := range got.Profiles {
		if p.Name == "" || p.Text == "" {
			t.Errorf("%+v", p)
		}
	}
	for _, k := range got.Kinds {
		if k.Name == "" {
			t.Errorf("%+v", k)
		}
	}
	for _, x := range got.Templates {
		if x.Name == "" {
			t.Errorf("%+v", x)
		}
	}

	code, body = ask(s, "PUT", "/api/states", []byte(`{"profile":"own","calm":{"moving":false},"own":[
		{"name":"Entspannt","when":["resting"],"minutes":45,"calm":true},
		{"name":"Gestresst","when":["howl"],"times":3,"minutes":10,"notify":true}]}`))
	got = statesJSON{}
	if err := json.Unmarshal([]byte(body), &got); code != 200 || err != nil {
		t.Fatalf("%d %v %s", code, err, body)
	}
	if len(got.Own) != 2 || got.Own[0].Name != "Gestresst" || !got.Own[0].Notify || got.Own[1].Notify {
		t.Errorf("restless goes first and keeps its message: %+v", got.Own)
	}
	if _, body = ask(s, "GET", "/api/reactions", nil); !strings.Contains(body, `"Gestresst"`) {
		t.Error("the own state is missing among the reactions")
	}
	if code, body = ask(s, "PUT", "/api/states", []byte(`{"own":[{"name":""}]}`)); code != 400 || !strings.Contains(body, "bad_state") {
		t.Errorf("%d %s", code, body)
	}
}
