package capture

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// liveParts is how many segments the playlist names. A player begins three before the end; the
	// rest are for one that fell behind.
	liveParts = 6
	// liveFor is how old the newest segment may be before the camera counts as gone.
	liveFor = 10 * time.Second
)

// live numbers the segments for players that cannot do WebRTC, such as the Apple Watch. They read
// the same segments the clips are cut from (HLS), so it costs no further encoding.
type live struct {
	mu    sync.Mutex
	runs  []time.Time // when ffmpeg began, as far as the segments reach back
	parts []part
	first int // the number of parts[0]
	cuts  int // how many breaks lie before parts[0]
}

type part struct {
	start time.Time // names the file
	at    time.Time // when it was seen; follows from the part before, so it never jumps
	cut   bool      // the stream was broken before it
}

func (l *live) begin(now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.runs = append(l.runs, now.Truncate(time.Second)) // as exact as the names of the segments
	for len(l.runs) > 1 && now.Sub(l.runs[0]) > keepSegments {
		l.runs = l.runs[1:]
	}
}

// add takes the segments that are new since the last time.
func (l *live) add(list []segment) {
	for _, s := range list {
		p := part{start: s.start, at: s.start}
		if n := len(l.parts); n > 0 {
			last := l.parts[n-1]
			if !s.start.After(last.start) {
				continue
			}
			for _, r := range l.runs {
				p.cut = p.cut || r.After(last.start) && !r.After(s.start)
			}
			if !p.cut {
				p.at = last.at.Add(segmentSeconds * time.Second)
			}
		}
		l.parts = append(l.parts, p)
	}
	for len(l.parts) > liveParts {
		if l.parts[0].cut {
			l.cuts++
		}
		l.parts = l.parts[1:]
		l.first++
	}
}

// Playlist lists the newest segments for a player, with addresses below base. It is empty while
// the camera gives nothing.
func (c *Camera) Playlist(base string, now time.Time) string {
	list := segments(c.Dir)
	if len(list) < 2 || now.Sub(list[len(list)-1].start) > liveFor {
		return ""
	}
	c.live.mu.Lock()
	defer c.live.mu.Unlock()
	c.live.add(list[:len(list)-1]) // ffmpeg still writes the last one
	var b strings.Builder
	fmt.Fprintf(&b, "#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:%d\n#EXT-X-MEDIA-SEQUENCE:%d\n#EXT-X-DISCONTINUITY-SEQUENCE:%d\n",
		segmentSeconds, c.live.first, c.live.cuts)
	for i, p := range c.live.parts {
		if p.cut {
			b.WriteString("#EXT-X-DISCONTINUITY\n")
		}
		if p.cut || i == 0 {
			fmt.Fprintf(&b, "#EXT-X-PROGRAM-DATE-TIME:%s\n", p.at.UTC().Format("2006-01-02T15:04:05.000Z"))
		}
		fmt.Fprintf(&b, "#EXTINF:%d.0,\n%s%d.ts\n", segmentSeconds, base, p.start.Unix())
	}
	return b.String()
}

// SegmentPath is where a segment named by a playlist lies, or empty for any other name.
func (c *Camera) SegmentPath(name string) string {
	n, err := strconv.ParseInt(strings.TrimSuffix(name, ".ts"), 10, 64)
	if err != nil || n <= 0 {
		return ""
	}
	return filepath.Join(c.Dir, strconv.FormatInt(n, 10)+".ts")
}
