package media

import (
	"bytes"
	"fmt"
	"io"
	"regexp"
	"sync"
	"time"
)

// quiet passes on what go2rtc writes, but the same line only once in a while. go2rtc tries a camera
// without power every second and complains each time.
type quiet struct {
	out  io.Writer
	mu   sync.Mutex
	rest []byte
	seen map[string]*repeat
}

type repeat struct {
	at    time.Time
	times int
}

var (
	stamp  = regexp.MustCompile(`^\d\d:\d\d:\d\d\.\d+ `)
	logins = regexp.MustCompile(`://[^@/\s]*@`)
)

// Write never fails, because go2rtc must not stop over its log.
func (q *quiet) Write(p []byte) (int, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.rest = append(q.rest, p...)
	for {
		i := bytes.IndexByte(q.rest, '\n')
		if i < 0 {
			break
		}
		q.line(string(bytes.TrimRight(q.rest[:i], "\r")), time.Now())
		q.rest = q.rest[i+1:]
	}
	if len(q.rest) > 64<<10 {
		q.rest = nil // not a log line
	}
	return len(p), nil
}

func (q *quiet) line(s string, now time.Time) {
	s = logins.ReplaceAllString(s, "://***@")
	key := stamp.ReplaceAllString(s, "")
	r := q.seen[key]
	if r != nil && now.Sub(r.at) < sameAgain {
		r.times++
		return
	}
	if r != nil && r.times > 0 {
		s += fmt.Sprintf(" (%d more since %s)", r.times, r.at.Format("15:04"))
	}
	if q.seen == nil || len(q.seen) > 500 {
		q.seen = map[string]*repeat{}
	}
	q.seen[key] = &repeat{at: now}
	fmt.Fprintln(q.out, s)
}
