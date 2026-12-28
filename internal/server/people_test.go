package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/tyesty/doggofon/internal/store"
)

func TestViewersOnlyWatch(t *testing.T) {
	s, db := hosted(t)
	for name, user := range map[string]string{"admin": `{"name":"A","admin":true}`, "viewer": `{"name":"B"}`} {
		if err := (store.Signins{Store: db}).CreateSession(hash(name), []byte(user), time.Now().Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	call := func(who, method, path string) int {
		r, _ := http.NewRequest(method, "https://doggofon.example"+path, http.NoBody)
		r.Header.Set("Authorization", "Bearer "+who)
		w := httptest.NewRecorder()
		s.Guarded().ServeHTTP(w, r)
		return w.Code
	}
	for _, c := range [][2]string{{"PUT", "/api/settings"}, {"PUT", "/api/reactions/bark"}, {"PUT", "/api/states"}, {"PUT", "/api/training"}, {"POST", "/api/cameras"},
		{"DELETE", "/api/cameras/a"}, {"DELETE", "/api//cameras/../cameras/a"}, {"GET", "/api/cameras/a/link"}, {"DELETE", "/api/sessions/1"}, {"GET", "/api/tokens"}, {"GET", "/api/people"}, {"POST", "/api/people/a/link"}} {
		if got := call("viewer", c[0], c[1]); got != http.StatusForbidden {
			t.Errorf("viewer %v: %d", c, got)
		}
		if got := call("admin", c[0], c[1]); got == http.StatusForbidden || got == http.StatusUnauthorized {
			t.Errorf("admin %v: %d", c, got)
		}
		if got := call("nobody", c[0], c[1]); got != http.StatusUnauthorized {
			t.Errorf("nobody %v: %d", c, got)
		}
	}
	for _, c := range [][2]string{{"GET", "/api/state"}, {"GET", "/api/sessions"}, {"GET", "/api/reactions"}, {"POST", "/api/session/stop"}} {
		if got := call("viewer", c[0], c[1]); got == http.StatusForbidden || got == http.StatusUnauthorized {
			t.Errorf("viewer %v: %d", c, got)
		}
	}
}
