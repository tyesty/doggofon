package server

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tyesty/doggofon/internal/store"
)

// everybody lists what every signed-in person may do. A new route has to be added here or to
// changes, so that nobody forgets to decide.
var everybody = []string{
	"GET /api/state", "GET /api/live", "GET /api/setup", "PUT /api/device", "DELETE /api/device/{token}",
	"GET /api/reactions", "GET /api/states", "GET /api/clip-span", "GET /api/labels", "GET /api/progress", "GET /api/training", "GET /api/soothe", "GET /api/search",
	"POST /api/session/start", "POST /api/session/stop",
	"GET /api/sessions", "GET /api/sessions/{id}", "PUT /api/sessions/{id}", "PUT /api/sessions/{id}/archive", "GET /api/sessions/{id}/report",
	"GET /api/sessions/{id}/clips/{event}", "GET /api/sessions/{id}/clips/{event}/still", "PUT /api/events/{id}/labels",
	"GET /api/voices/{voice}", "GET /api/cameras/{id}/places", "GET /api/cameras/{id}/picture", "GET /api/news", "GET /api/notices/{id}/picture", "GET /api/cameras/{id}/live.m3u8", "GET /api/cameras/{id}/live/{segment}",
	"POST /api/cameras/{id}/play", "POST /api/cameras/{id}/watch", "POST /api/cameras/{id}/move", "POST /api/cameras/{id}/stop",
	"POST /api/cameras/{id}/places/{place}/go", "POST /api/cameras/{id}/treat", "PUT /api/cameras/{id}/follow", "PUT /api/cameras/{id}/test",
	// also for a device that films, see mayPublish
	"POST /api/cameras/{id}/publish", "GET /api/cameras/{id}/ice", "GET /api/cameras/{id}/calls", "PUT /api/cameras/{id}/battery", "GET /api/cameras/{id}/voices/{voice}",
	// open to everybody: it checks the key of the camera itself
	"POST /api/camera-login",
}

func TestEveryRouteIsDecided(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	route := regexp.MustCompile(`mux\.HandleFunc\("([A-Z]+ /api/[^"]+)"`)
	found := []string{}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range route.FindAllStringSubmatch(string(raw), -1) {
			found = append(found, m[1])
			if slices.Contains(changes, m[1]) == slices.Contains(everybody, m[1]) {
				t.Errorf("%s: decide whether it is for admins (changes) or for everybody", m[1])
			}
		}
	}
	for _, r := range slices.Concat(changes, everybody) {
		if !slices.Contains(found, r) {
			t.Errorf("%s does not exist", r)
		}
	}
}

// Who is signed out must not go on watching.
func TestLiveEndsWithTheSignIn(t *testing.T) {
	s, db := hosted(t)
	in := store.Signins{Store: db}
	if err := in.CreateSession(hash("phone"), []byte(`{"subject":"1"}`), time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	web := httptest.NewServer(s.Guarded())
	defer web.Close()
	ctx, stop := context.WithTimeout(t.Context(), 10*time.Second)
	defer stop()
	r, _ := http.NewRequestWithContext(ctx, "GET", web.URL+"/api/live", nil)
	r.Header.Set("Authorization", "Bearer phone")
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if _, err := io.ReadFull(resp.Body, make([]byte, 20)); err != nil {
		t.Fatal(err)
	}
	if err := in.DeleteSession(hash("phone")); err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(io.Discard, resp.Body); err != nil {
		t.Fatal("the stream goes on:", err)
	}
	if h := resp.Header.Get("Content-Security-Policy"); !strings.Contains(h, "base-uri 'none'") {
		t.Error(h)
	}
}
