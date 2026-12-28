package media

import (
	"bytes"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"
)

func TestTheEndOfAStreamIsWrittenDown(t *testing.T) {
	var out bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&out, nil)))
	defer slog.SetDefault(old)
	m, now := &Manager{}, time.Now()
	for range 5 {
		m.ended("a", now, time.Time{}, errors.New("no power"))
	}
	if n := strings.Count(out.String(), "no power"); n != 1 {
		t.Errorf("%d times", n)
	}
	m.ended("a", now.Add(-time.Minute), now.Add(-20*time.Second), errors.New("hung up"))
	if !strings.Contains(out.String(), "after=1m0s silent=20s") {
		t.Error(out.String())
	}
	m.ended("a", now, time.Time{}, errors.New("no power"))
	if n := strings.Count(out.String(), "no power"); n != 2 {
		t.Errorf("after it worked: %d times", n)
	}
}
