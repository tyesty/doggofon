package server

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestStill(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg")
	}
	s, _ := hosted(t)
	s.ffmpeg = ffmpeg
	for event, seconds := range map[int64]string{1: "7", 2: "1"} { // the second is shorter than the lead
		clip := s.hub.ClipPath(3, event)
		if err := os.MkdirAll(filepath.Dir(clip), 0o700); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command(ffmpeg, "-v", "error", "-f", "lavfi", "-i", "testsrc=s=1280x720:r=5:d="+seconds, clip).CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
	}
	for _, p := range []string{"/api/sessions/3/clips/1/still", "/api/sessions/3/clips/2/still"} {
		if code, body := ask(s, "GET", p, nil); code != 200 || len(body) < 1000 || body[:2] != "\xff\xd8" {
			t.Errorf("%s: %d, %d bytes", p, code, len(body))
		}
	}
	if code, _ := ask(s, "GET", "/api/sessions/3/clips/9/still", nil); code != 404 {
		t.Errorf("a still without a clip: %d", code)
	}
}
