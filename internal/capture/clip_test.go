package capture

import (
	"context"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestClipIsCutToTheTime(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("needs ffmpeg")
	}
	dir := t.TempDir()
	const t0 = 1_700_000_000
	// Ten seconds in pieces of two, named by their start like those of a camera.
	out, err := exec.Command(ffmpeg, "-v", "error", "-f", "lavfi", "-i", "testsrc=s=320x180:r=10:d=10", "-f", "lavfi", "-i", "sine=d=10",
		"-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", "-force_key_frames", "expr:gte(t,n_forced*2)", "-c:a", "aac",
		"-f", "segment", "-segment_time", "2", "-segment_format", "mpegts", filepath.Join(dir, "p%d.ts")).CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for i := range 5 {
		if err := os.Rename(filepath.Join(dir, fmt.Sprintf("p%d.ts", i)), filepath.Join(dir, fmt.Sprintf("%d.ts", t0+2*i))); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct{ from, to, want float64 }{
		{3.5, 7, 3.5}, {4, 5, 1}, {-3, 2.5, 2.5}, {8.5, 20, 1.5},
	} {
		at := func(s float64) time.Time { return time.Unix(t0, 0).Add(time.Duration(s * float64(time.Second))) }
		file := filepath.Join(dir, "clip.mp4")
		if err := Clip(context.Background(), ffmpeg, dir, at(c.from), at(c.to), file); err != nil {
			t.Fatal(err)
		}
		raw, err := exec.Command("ffprobe", "-v", "error", "-show_entries", "format=duration", "-of", "csv=p=0", file).Output()
		if err != nil {
			t.Skip("needs ffprobe")
		}
		if got, _ := strconv.ParseFloat(strings.TrimSpace(string(raw)), 64); math.Abs(got-c.want) > 0.2 {
			t.Errorf("%v to %v: %v seconds, want %v", c.from, c.to, got, c.want)
		}
	}
	if Clip(context.Background(), ffmpeg, dir, time.Unix(t0+60, 0), time.Unix(t0+65, 0), filepath.Join(dir, "none.mp4")) == nil {
		t.Error("a clip without a recording")
	}
}
