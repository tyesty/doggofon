package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/tyesty/doggofon/internal/store"
	"github.com/tyesty/doggofon/internal/watch"
)

func ask(s *Server, method, path string, body []byte) (int, string) {
	r := httptest.NewRequest(method, path, bytes.NewReader(body))
	r.Header.Set("Accept-Language", "de")
	w := httptest.NewRecorder()
	s.routes().ServeHTTP(w, r)
	return w.Code, w.Body.String()
}

func TestProgressTriggersAndReport(t *testing.T) {
	s, db := hosted(t)
	now := time.Now().Truncate(time.Second)
	add := func(start time.Time, length, target time.Duration, events ...store.Event) int64 {
		v, err := db.StartSession(start, target)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range events {
			from := start.Add(e.Start.Sub(time.Time{}))
			e.SessionID, e.Start, e.End = v.ID, from, from.Add(10*time.Second)
			if _, err := db.AddEvent(e); err != nil {
				t.Fatal(err)
			}
		}
		if err := db.EndSession(v.ID, start.Add(length)); err != nil {
			t.Fatal(err)
		}
		return v.ID
	}
	after := func(d time.Duration) time.Time { return time.Time{}.Add(d) }
	// Whole weeks apart, so they lie in three calendar weeks at any time of the week.
	recent := now.Add(-2 * time.Hour)
	bell := []store.Cue{{Kind: "doorbell", Seconds: 9}}
	add(recent.AddDate(0, 0, -14), time.Hour, 0, store.Event{Kind: "bark", Start: after(10 * time.Minute), Before: bell})
	add(recent.AddDate(0, 0, -7), time.Hour, 0)
	add(recent.AddDate(0, 0, -7), 20*time.Second, 0)
	last := add(recent, time.Hour, 0, store.Event{Kind: "bark", Start: after(30 * time.Minute), Before: bell}, store.Event{Kind: "howl", Start: after(40 * time.Minute)})

	p, err := s.getProgress("de")
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Sessions) != 3 || p.Skipped != 1 || len(p.Weeks) != 3 || p.Weeks[0].Quiet != 600 || !p.Sessions[1].Silent || p.Sessions[1].Quiet != 3600 || p.Sessions[1].Percent != 100 {
		t.Errorf("%+v", p)
	}
	if p.Sounds != 3 || p.Unclear != 1 || len(p.Triggers) != 1 || p.Triggers[0] != (triggerJSON{"Türklingel", 2}) {
		t.Errorf("%+v", p)
	}
	suggested := func() string {
		_, body := ask(s, "GET", "/api/sessions/"+string(rune('0'+last)), nil)
		var out struct{ Events []eventJSON }
		if err := json.Unmarshal([]byte(body), &out); err != nil || len(out.Events) != 2 {
			t.Fatalf("%v %s", err, body)
		}
		if len(out.Events[0].Before) != 1 || out.Events[1].Suggested != "" {
			t.Errorf("%+v", out.Events)
		}
		return out.Events[0].Suggested
	}
	if got := suggested(); got != "Türklingel" {
		t.Errorf("%q", got)
	}
	if _, err := db.SetLabels(1, []string{"Briefträger"}); err != nil {
		t.Fatal(err)
	}
	if got := suggested(); got != "Briefträger" {
		t.Errorf("not learned from the label: %q", got)
	}
	_, body := ask(s, "GET", "/api/sessions/"+string(rune('0'+last))+"/report", nil)
	for _, want := range []string{"war 1 Std. allein", "99 % der Zeit", "Erster Laut nach 30 Min.", "Bellt 1-mal, Heult 1-mal", "Türklingel 1-mal"} {
		if !strings.Contains(body, want) {
			t.Errorf("%q is missing in %s", want, body)
		}
	}
	if strings.Contains(body, "..") {
		t.Errorf("%s", body)
	}
	v, events, _ := load(db, last)
	m := reportNotice(db, watch.Notice{Kind: watch.NoticeReport, Session: last}, "en", v, events)
	if raw, _ := json.Marshal(m.Payload); !strings.Contains(string(raw), "was alone for 1 h") || strings.Contains(string(raw), "%!") {
		t.Errorf("%s", raw)
	}

	if code, _ := ask(s, "PUT", "/api/training", []byte(`{"goal":5}`)); code != http.StatusBadRequest {
		t.Errorf("%d", code)
	}
	if _, body := ask(s, "PUT", "/api/training", []byte(`{"goal":3600}`)); !strings.Contains(body, `"goal":3600,"next":1260,"reason":"first"`) {
		t.Errorf("%s", body) // median of 10, 30 and 60 minutes, minus a third
	}
	add(now.Add(-time.Hour), 21*time.Minute, 21*time.Minute)
	if _, body := ask(s, "GET", "/api/training", nil); !strings.Contains(body, `"next":1500,"reason":"calm","best":1260`) {
		t.Errorf("%s", body)
	}
	for _, tool := range []string{"progress", "training"} {
		if out, err := s.callTool(tool, mcpArgs{}); err != nil || out == "" || strings.Contains(out, "%!") {
			t.Errorf("%s: %v %s", tool, err, out)
		}
	}
}

func TestVoices(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg")
	}
	s, _ := hosted(t)
	s.ffmpeg, s.voices = ffmpeg, t.TempDir()
	tone, err := exec.Command(ffmpeg, "-v", "error", "-f", "lavfi", "-i", "sine=d=2", "-f", "wav", "-").Output()
	if err != nil {
		t.Fatal(err)
	}
	if code, body := ask(s, "POST", "/api/voices?name=Hallo", tone); code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	if _, body := ask(s, "GET", "/api/soothe", nil); body != `{"auto":false,"voice":1,"voices":[{"id":1,"name":"Hallo","seconds":2}]}`+"\n" {
		t.Errorf("%s", body)
	}
	if code, body := ask(s, "GET", "/api/voices/1", nil); code != 200 || !strings.Contains(body[:32], "ftyp") {
		t.Errorf("%d", code)
	}
	playlist := []byte("#EXTM3U\n#EXTINF:1,\nfile:///etc/passwd\n")
	for _, bad := range [][]byte{nil, []byte("nonsense"), playlist} {
		if code, _ := ask(s, "POST", "/api/voices?name=x", bad); code != http.StatusBadRequest {
			t.Errorf("%d for %.10s", code, bad)
		}
	}
	if code, _ := ask(s, "PUT", "/api/soothe", []byte(`{"auto":true,"voice":9}`)); code != http.StatusBadRequest {
		t.Errorf("%d", code)
	}
	if code, _ := ask(s, "DELETE", "/api/voices/1", nil); code != http.StatusNoContent {
		t.Errorf("%d", code)
	}
	if s.hub.Soothe() != (watch.Soothe{}) {
		t.Error("a deleted voice is still chosen")
	}
}

func TestAFilmingPhoneMayFetchWhatItPlays(t *testing.T) {
	s, _ := hosted(t)
	h, key := s.Guarded(), s.cameraKey("a")
	for path, want := range map[string]int{"/api/cameras/a/calls": 404, "/api/cameras/a/voices/1": 404, "/api/cameras/b/calls": 401, "/api/cameras/a/voices/": 401, "/api/cameras/a/voices/1/2": 401, "/api/voices/1": 401, "/api/soothe": 401, "/api/progress": 401, "/api/training": 401} {
		if got := status(h, "GET", path, key); got != want {
			t.Errorf("%s: %d", path, got)
		}
	}
	if got := status(h, "POST", "/api/cameras/a/play", key); got != http.StatusUnauthorized {
		t.Errorf("play: %d", got)
	}
}
