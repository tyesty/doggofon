package capture

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestPlaylist(t *testing.T) {
	c := &Camera{Dir: t.TempDir()}
	const t0 = 1_700_000_000
	at := func(s int64) time.Time { return time.Unix(t0+s, 0) }
	write := func(s int64) {
		if err := os.WriteFile(filepath.Join(c.Dir, strconv.FormatInt(t0+s, 10)+".ts"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	has := func(when string, now int64, want ...string) {
		t.Helper()
		got := c.Playlist("live/", at(now))
		for _, w := range want {
			if !strings.Contains(got, w) {
				t.Errorf("%s: %q is missing in\n%s", when, w, got)
			}
		}
	}
	if got := c.Playlist("live/", at(0)); got != "" {
		t.Errorf("without segments: %s", got)
	}
	c.live.begin(at(0))
	write(1)
	if got := c.Playlist("live/", at(2)); got != "" {
		t.Errorf("only a segment that is being written: %s", got)
	}
	// Names are whole seconds and jump a little; the times must not.
	for _, s := range []int64{3, 6, 7} {
		write(s)
	}
	has("begin", 8, "MEDIA-SEQUENCE:0\n", "DISCONTINUITY-SEQUENCE:0\n", "live/1700000001.ts\n", "live/1700000006.ts\n")
	got := c.Playlist("live/", at(8))
	if strings.Contains(got, "1700000007.ts") || strings.Contains(got, "DISCONTINUITY\n") || strings.Count(got, "DATE-TIME") != 1 {
		t.Errorf("unexpected:\n%s", got)
	}
	// The stream breaks and comes back.
	c.live.begin(at(11))
	for _, s := range []int64{11, 13} {
		write(s)
	}
	has("after a break", 14, "MEDIA-SEQUENCE:0\n", "#EXT-X-DISCONTINUITY\n#EXT-X-PROGRAM-DATE-TIME:2023-11-14T22:13:31.000Z\n#EXTINF:2.0,\nlive/1700000011.ts\n")
	for s := int64(15); s <= 25; s += 2 {
		write(s)
	}
	has("the window moves on", 26, "MEDIA-SEQUENCE:5\n", "DISCONTINUITY-SEQUENCE:1\n", "DATE-TIME:2023-11-14T22:13:33.000Z\n#EXTINF:2.0,\nlive/1700000013.ts\n")
	if got := c.Playlist("live/", at(40)); got != "" {
		t.Errorf("the camera is gone: %s", got)
	}
	for _, name := range []string{"", "../../doggofon.db", "x.ts", "-1.ts"} {
		if p := c.SegmentPath(name); p != "" {
			t.Errorf("%q leads to %s", name, p)
		}
	}
}
