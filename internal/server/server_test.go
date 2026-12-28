package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tyesty/doggofon/internal/auth"
	"github.com/tyesty/doggofon/internal/camera"
	"github.com/tyesty/doggofon/internal/media"
	"github.com/tyesty/doggofon/internal/store"
	"github.com/tyesty/doggofon/internal/text"
	"github.com/tyesty/doggofon/internal/watch"
)

func hosted(t *testing.T) (*Server, *store.Store) {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "doggofon.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	a, err := auth.New(context.Background(), auth.Config{}, store.Signins{Store: db})
	if err != nil {
		t.Fatal(err)
	}
	hub := watch.NewHub(context.Background(), db, nil, "", t.TempDir(), func(string) string { return "" })
	kinds := camera.NewRegistry(camera.Phone{}, camera.RTSP{}, camera.File{})
	m, err := media.New(media.Options{Cameras: kinds})
	if err != nil {
		t.Fatal(err)
	}
	return New(Options{Key: "secret", Auth: a, PublicURL: "https://doggofon.example", Cameras: kinds}, hub, db, m), db
}

func status(h http.Handler, method, path, cookie string) int {
	r := httptest.NewRequest(method, "https://doggofon.example"+path, strings.NewReader("{}"))
	if cookie != "" {
		r.AddCookie(&http.Cookie{Name: cookieName, Value: cookie})
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w.Code
}

func TestEverythingNeedsASignIn(t *testing.T) {
	s, _ := hosted(t)
	h := s.Guarded()
	for _, c := range [][2]string{{"GET", "/api/state"}, {"GET", "/api/live"}, {"GET", "/api/setup"}, {"GET", "/api/sessions"}, {"GET", "/api/sessions/1/clips/1"},
		{"POST", "/api/session/start"}, {"POST", "/api/session/stop"}, {"POST", "/api/cameras"}, {"DELETE", "/api/cameras/a"}, {"POST", "/api/cameras/a/watch"},
		{"POST", "/api/cameras/a/publish"}, {"GET", "/api/cameras/a/link"}, {"PUT", "/api/device"}, {"GET", "/api/reactions"}, {"GET", "/api/clip-span"}, {"PUT", "/api/clip-span"}, {"GET", "/api/stats"}, {"PUT", "/api/cameras/a/battery"}, {"POST", "/api/cameras/a/move"}, {"POST", "/api/cameras/a/stop"}, {"GET", "/api/cameras/a/places"}, {"POST", "/api/cameras/a/places"}, {"DELETE", "/api/cameras/a/places/1"}, {"POST", "/api/cameras/a/places/1/go"}, {"PUT", "/api/cameras/a/follow"}, {"PUT", "/api/cameras/a/test"}, {"PUT", "/api/reactions/cough"}, {"PUT", "/api/settings"}, {"GET", "/api/states"}, {"PUT", "/api/states"}} {
		if got := status(h, c[0], c[1], ""); got != http.StatusUnauthorized {
			t.Errorf("%s %s without sign-in: %d", c[0], c[1], got)
		}
	}
	if got := status(h, "GET", "/healthz", ""); got != http.StatusOK {
		t.Errorf("healthz: %d", got)
	}
}

func TestCameraKeyOnlyPublishesItsOwnCamera(t *testing.T) {
	s, _ := hosted(t)
	h, key := s.Guarded(), s.cameraKey("a")
	// 404 means let through: this camera does not exist in the test.
	if got := status(h, "POST", "/api/cameras/a/publish", key); got != http.StatusNotFound {
		t.Errorf("own camera: %d", got)
	}
	for _, c := range [][2]string{{"POST", "/api/cameras/b/publish"}, {"POST", "/api/cameras/a/watch"}, {"POST", "/api/cameras/a/move"}, {"GET", "/api/cameras/a/link"}, {"GET", "/api/state"},
		{"DELETE", "/api/cameras/a"}, {"GET", "/api/cameras/a/publish"}, {"POST", "/api/cameras/x/../a/watch"}} {
		if got := status(h, c[0], c[1], key); got != http.StatusUnauthorized {
			t.Errorf("%s %s with a camera key: %d", c[0], c[1], got)
		}
	}
}

func TestSignInWorksAndEnds(t *testing.T) {
	s, db := hosted(t)
	sum := sha256.Sum256([]byte("tok"))
	hash := hex.EncodeToString(sum[:])
	keep := store.Signins{Store: db}
	if err := keep.CreateSession(hash, []byte(`{"name":"Anna","admin":true}`), time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	get := func() int {
		r := httptest.NewRequest("GET", "https://doggofon.example/api/state", nil)
		r.Header.Set("Authorization", "Bearer tok")
		w := httptest.NewRecorder()
		s.Guarded().ServeHTTP(w, r)
		return w.Code
	}
	if got := get(); got != http.StatusOK {
		t.Fatalf("signed in: %d", got)
	}
	if err := db.SetDevice(store.Device{Token: "ab"}, hash); err != nil {
		t.Fatal(err)
	}
	if err := keep.DeleteSession(hash); err != nil {
		t.Fatal(err)
	}
	if got := get(); got != http.StatusUnauthorized {
		t.Fatalf("signed out: %d", got)
	}
	if list, _ := db.Devices(""); len(list) != 0 {
		t.Error("a signed-out phone still gets notifications")
	}
}

func TestAssistantTokenOnlyOpensMCP(t *testing.T) {
	s, db := hosted(t)
	if err := db.AddToken("Assistant", hash("doggofon_test"), "Anna", "1"); err != nil {
		t.Fatal(err)
	}
	call := func(method, path, token, body string) (int, string) {
		r := httptest.NewRequest(method, "https://doggofon.example"+path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		s.Guarded().ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	const list = `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	if code, _ := call("POST", "/mcp", "wrong", list); code != http.StatusUnauthorized {
		t.Errorf("wrong token: %d", code)
	}
	if code, _ := call("POST", "/mcp", "", list); code != http.StatusUnauthorized {
		t.Errorf("no token: %d", code)
	}
	if code, body := call("POST", "/mcp", "doggofon_test", list); code != http.StatusOK || !strings.Contains(body, `"start_session"`) {
		t.Errorf("tools: %d %s", code, body)
	}
	if _, body := call("POST", "/mcp", "doggofon_test", `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"start_session"}}`); !strings.Contains(body, "connect a camera first") {
		t.Errorf("start without a camera: %s", body)
	}
	if _, body := call("POST", "/mcp", "doggofon_test", `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"status","arguments":{}}}`); !strings.Contains(body, "No camera is set up") {
		t.Errorf("status: %s", body)
	}
	for _, path := range []string{"/api/state", "/api/tokens", "/api/sessions/1/clips/1"} {
		if code, _ := call("GET", path, "doggofon_test", ""); code != http.StatusUnauthorized {
			t.Errorf("%s with an assistant's token: %d", path, code)
		}
	}
}

func TestSummaryNeverHidesAGap(t *testing.T) {
	s, db := hosted(t)
	start := time.Now().Add(-time.Hour)
	v, err := db.StartSession(start, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.AddEvent(store.Event{SessionID: v.ID, CameraID: "a", Kind: "no_picture", Start: start, End: start.Add(10 * time.Minute)}); err != nil {
		t.Fatal(err)
	}
	text, err := s.mcpSession(mcpArgs{})
	if err != nil || !strings.Contains(text, "no signal for 10m0s") {
		t.Errorf("%v %s", err, text)
	}
}

func TestNoticeSpeaksTheLanguageOfThePhone(t *testing.T) {
	raw, _ := json.Marshal(notice(watch.Notice{Kind: "bark", Camera: "Flur", Session: 7}, "de").Payload)
	for _, want := range []string{`"title":"Bello bellt"`, `"body":"Kamera „Flur“"`, `"time-sensitive"`, `"session":7`} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("%s lacks %s", raw, want)
		}
	}
	raw, _ = json.Marshal(notice(watch.Notice{Kind: watch.NoticeBattery, Camera: "Flur", Level: 18}, "de").Payload)
	for _, want := range []string{`"title":"Akku fast leer"`, `Kamera „Flur“ hat noch 18 %.`, `"time-sensitive"`} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("%s lacks %s", raw, want)
		}
	}
	m := notice(watch.Notice{Kind: "resting"}, "en")
	raw, _ = json.Marshal(m.Payload)
	if !strings.Contains(string(raw), "Bello is resting again") || strings.Contains(string(raw), `"sound"`) || m.Collapse == "" {
		t.Errorf("%s", raw)
	}
}

func TestActivityPayload(t *testing.T) {
	start := time.UnixMilli(1_800_000_000_000)
	u := watch.Update{Mood: watch.Mood{Kind: "resting", Since: start}, Session: store.Session{ID: 7, Start: start}}
	raw, _ := json.Marshal(activity(u, "start", "de").Payload)
	for _, want := range []string{`"attributes-type":"DoggofonAttributes"`, `"attributes":{"session":7,"start":1800000000}`, `"text":"Bello ruht"`, `"tone":"calm"`, `"stale-date"`} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("%s lacks %s", raw, want)
		}
	}
	u.Session.End = start.Add(time.Hour)
	raw, _ = json.Marshal(activity(u, "end", "de").Payload)
	if !strings.Contains(string(raw), `"end":1800003600`) || !strings.Contains(string(raw), "dismissal-date") {
		t.Errorf("%s", raw)
	}
}

// TestMain gives the dog a name, as on a server that has been set up.
func TestMain(m *testing.M) {
	text.SetDog("Bello")
	os.Exit(m.Run())
}

func TestOnlyAnAdminNamesTheDog(t *testing.T) {
	s, db := hosted(t)
	defer text.SetDog(text.Dog())
	put := func(user, body string) int {
		if err := (store.Signins{Store: db}).CreateSession(hash(user), []byte(user), time.Now().Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
		defer (store.Signins{Store: db}).DeleteSession(hash(user))
		r := httptest.NewRequest("PUT", "https://doggofon.example/api/settings", strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+user)
		w := httptest.NewRecorder()
		s.Guarded().ServeHTTP(w, r)
		return w.Code
	}
	const admin, member = `{"name":"A","admin":true}`, `{"name":"B"}`
	if got := put(member, `{"dog":"Rex"}`); got != http.StatusForbidden || text.Dog() != "Bello" {
		t.Errorf("member: %d", got)
	}
	if got := put(admin, `{"dog":"  "}`); got != http.StatusBadRequest {
		t.Errorf("empty: %d", got)
	}
	if got := put(admin, `{"dog":" Bello "}`); got != http.StatusNoContent || text.Dog() != "Bello" {
		t.Errorf("admin: %d", got)
	}
	if v, _ := db.Setting(SettingDog); v != "Bello" {
		t.Error("not stored")
	}
}
