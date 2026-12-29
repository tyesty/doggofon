package server

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/tyesty/doggofon/internal/push"
	"github.com/tyesty/doggofon/internal/watch"
)

func TestPictureOfNotification(t *testing.T) {
	s, db := hosted(t)
	n := NewNotifier(push.NewRelay(), db)
	s.opt.Notifier = n
	n.Picture = func(camera string) ([]byte, error) {
		if camera == "blind" {
			return nil, nil
		}
		return []byte("jpeg of " + camera), nil
	}
	word := func(camera string) (string, map[string]any) {
		id := n.take(camera)
		raw, err := json.Marshal(illustrate(notice(watch.Notice{Kind: "bark", Camera: "Flur"}, "de"), id, camera).Payload)
		if err != nil {
			t.Fatal(err)
		}
		var p map[string]any
		if err := json.Unmarshal(raw, &p); err != nil {
			t.Fatal(err)
		}
		return id, p
	}
	get := func(id string) (int, string) {
		w := httptest.NewRecorder()
		s.routes().ServeHTTP(w, httptest.NewRequest("GET", "/api/notices/"+id+"/picture", nil))
		return w.Code, w.Body.String()
	}

	first, p := word("hall")
	aps := p["aps"].(map[string]any)
	if p["picture"] != first || p["camera"] != "hall" || aps["mutable-content"] != 1.0 || aps["category"] != "picture" {
		t.Fatal(p)
	}
	if code, body := get(first); code != 200 || body != "jpeg of hall" {
		t.Fatal(code, body)
	}
	if code, _ := get("made-up"); code != 404 {
		t.Fatal(code)
	}
	for _, camera := range []string{"", "blind"} {
		if id, p := word(camera); id != "" || p["picture"] != nil || p["aps"].(map[string]any)["mutable-content"] != nil {
			t.Fatal(id, p)
		}
	}
	for range keepPictures {
		n.take("hall")
	}
	if code, _ := get(first); code != 404 || len(n.pictures) != keepPictures {
		t.Fatal(code, len(n.pictures))
	}
}
