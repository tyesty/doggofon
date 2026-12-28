package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestStats(t *testing.T) {
	s, _ := hosted(t)
	if got := httptest.NewRecorder(); true {
		s.adminsOnly(s.routes()).ServeHTTP(got, httptest.NewRequest("GET", "/api/stats", nil))
		if got.Code != http.StatusForbidden {
			t.Errorf("without an admin: %d", got.Code)
		}
	}
	s.opt.Auth, s.opt.Version, s.hub.KeepClips = nil, "1.2.3", 30*24*time.Hour
	read := func() (v statsJSON) {
		w := httptest.NewRecorder()
		s.stats(w, httptest.NewRequest("GET", "/api/stats", nil))
		if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil || w.Code != http.StatusOK {
			t.Fatal(w.Code, err)
		}
		return v
	}
	if v := read(); v.Clips != 0 || v.Bytes != 0 || v.Version != "1.2.3" || v.KeepDays != 30 || v.Free == 0 || v.Free > v.Total {
		t.Errorf("nothing recorded yet: %+v", v)
	}
	for name, size := range map[string]int{"1/1.mp4": 1000, "1/1.jpg": 10, "2/7.mp4": 500} {
		p := filepath.Join(s.hub.ClipRoot(), name)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, make([]byte, size), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if v := read(); v.Clips != 2 || v.Bytes != 1510 {
		t.Errorf("%+v", v)
	}
}
