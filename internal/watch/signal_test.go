package watch

import (
	"slices"
	"testing"

	"github.com/tyesty/doggofon/internal/store"
)

func TestAShortDropoutIsNoNewsWhileOthersWatch(t *testing.T) {
	for name, c := range map[string]struct {
		other bool // another camera works all the time
		works func(second int) bool
		want  []string
	}{
		"a minute, others watch": {true, func(s int) bool { return s < 100 || s > 170 }, nil},
		"gone, others watch":     {true, func(s int) bool { return s < 100 || s > 400 }, []string{NoticeLost, NoticeBack}},
		"a minute, alone":        {false, func(s int) bool { return s < 100 || s > 170 }, []string{NoticeLost, NoticeBack}},
		"comes and goes, alone":  {false, func(s int) bool { return s < 100 || s > 170 && s < 200 || s > 260 }, []string{NoticeLost, NoticeBack}},
	} {
		var got []string
		h := &Hub{cameras: map[string]*watched{}, session: &store.Session{Start: at(0)}}
		h.Notify = func(n Notice) { got = append(got, n.Kind) }
		flaky := &watched{Camera: store.Camera{ID: "a"}, tracker: NewTracker(DefaultTuning())}
		h.cameras["a"] = flaky
		list := []*watched{flaky}
		if c.other {
			o := &watched{Camera: store.Camera{ID: "b"}, tracker: NewTracker(DefaultTuning())}
			h.cameras["b"], list = o, append(list, o)
		}
		for s := range 600 {
			for _, w := range list {
				if w != flaky || c.works(s) {
					play(w.tracker, s, s+1, nil, func(int) bool { return false })
				}
				w.tracker.Tick(at(float64(s + 1)))
				h.checkSignal(w, at(float64(s+1)))
			}
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: %v instead of %v", name, got, c.want)
		}
	}
}
