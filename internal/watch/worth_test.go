package watch

import (
	"testing"

	"github.com/tyesty/doggofon/internal/store"
)

func TestOnlyCamerasThatShowTheDogKeepAClip(t *testing.T) {
	e := func(id int64, cam, kind string, from, to, peak float64, seen int) store.Event {
		return store.Event{ID: id, CameraID: cam, Kind: kind, Start: at(from), End: at(to), Peak: peak, Seen: seen}
	}
	for name, c := range map[string]struct {
		all  []store.Event
		want []int64
	}{
		"two show it":                 {[]store.Event{e(1, "a", "howl", 0, 9, -10, 0), e(2, "b", "howl", 1, 9, -30, 3), e(3, "c", "whine", 2, 5, -40, 1)}, []int64{2, 3}},
		"nobody: the loudest":         {[]store.Event{e(1, "a", "howl", 0, 9, -30, 0), e(2, "b", "howl", 1, 9, -10, 0), e(3, "c", "howl", 2, 5, -40, 0)}, []int64{2}},
		"nobody: where it moved last": {[]store.Event{e(4, "c", KindMoving, -30, -20, 0.1, 0), e(1, "a", "howl", 0, 9, -30, 0), e(2, "b", "howl", 1, 9, -10, 0), e(3, "c", "howl", 2, 5, -40, 0)}, []int64{4, 3}},
		"the loudest is blind":        {[]store.Event{e(1, "a", "howl", 0, 9, -30, 0), e(2, "b", "howl", 1, 9, -10, 0), e(3, "b", KindNoPicture, 0, 20, 0, 0)}, []int64{1, 3}},
		"another howl later":          {[]store.Event{e(1, "a", "howl", 0, 9, -30, 0), e(2, "b", "howl", 60, 70, -10, 2)}, []int64{1, 2}},
		"a doorbell":                  {[]store.Event{e(1, "a", "doorbell", 0, 2, -30, 5), e(2, "b", "doorbell", 0, 2, -10, 0)}, []int64{2}},
		"movement":                    {[]store.Event{e(1, "a", KindMoving, 0, 2, 0.1, 0), e(2, "b", KindMoving, 0, 2, 0.2, 3)}, []int64{1, 2}},
	} {
		var got []int64
		for _, v := range c.all {
			if shows(v.ID, c.all) {
				got = append(got, v.ID)
			}
		}
		if len(got) != len(c.want) {
			t.Errorf("%s: %v instead of %v", name, got, c.want)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("%s: %v instead of %v", name, got, c.want)
			}
		}
	}
}
