package server

import (
	"strings"
	"testing"
	"time"

	"github.com/tyesty/doggofon/internal/store"
	"github.com/tyesty/doggofon/internal/watch"
)

func TestHeadline(t *testing.T) {
	v := store.Session{Start: time.Date(2026, 12, 22, 14, 0, 0, 0, time.Local)}
	sum := func(unknown, percent, episodes, seconds int) watch.Summary {
		m := watch.Summary{Seconds: 3600, Unknown: unknown, Percent: percent, FirstSound: 18 * 60}
		m.Sounds.Episodes, m.Sounds.Seconds = episodes, seconds
		return m
	}
	for _, c := range []struct {
		name string
		m    watch.Summary
		want string
	}{
		{"calm", sum(0, 98, 0, 0), "Alles ruhig"},
		{"walking", sum(0, 60, 0, 0), "Kein Laut, aber"},
		{"once", sum(0, 97, 1, 10), "14:18"},
		{"few", sum(0, 97, 3, 30), "3-mal kurz"},
		{"one long howl", sum(0, 80, 1, 700), "öfter"},
		{"often", sum(0, 70, 12, 300), "öfter"},
		{"a gap is never good news", sum(30, 100, 0, 0), ""},
		{"mostly unknown", sum(1200, 100, 1, 10), ""},
	} {
		got := headline("de", v, c.m)
		if c.want == "" && got != "" || !strings.Contains(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}
