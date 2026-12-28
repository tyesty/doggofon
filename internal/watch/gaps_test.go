package watch

import (
	"slices"
	"testing"

	"github.com/tyesty/doggofon/internal/store"
)

func TestACameraThatComesAndGoesIsOneEntry(t *testing.T) {
	id := int64(0)
	e := func(cam, kind string, from, to float64) store.Event {
		id++
		return store.Event{ID: id, CameraID: cam, Kind: kind, Start: at(from), End: at(to)}
	}
	b := Bouts([]store.Event{
		e("off", KindNoPicture, 0, 5000), e("off", KindNoSound, 0, 5000),
		// Doggofon restarts: everything is gone.
		e("a", KindNoPicture, 100, 104), e("b", KindNoPicture, 100, 104), e("a", KindNoPicture, 104, 118), e("b", KindNoSound, 104, 110),
		e("a", "bark", 300, 310),
		// One drops out again and again.
		e("b", KindNoPicture, 1000, 1049), e("b", KindNoSound, 1000, 1059), e("b", KindNoPicture, 1130, 1245),
		e("b", KindNoSound, 3000, 3018),
	})
	type row struct {
		kinds   int
		cameras int
		parts   int
	}
	var got []row
	for _, x := range b {
		got = append(got, row{len(x.Kinds), len(x.Views), len(x.Parts)})
	}
	if want := []row{{2, 1, 2}, {2, 2, 4}, {1, 1, 1}, {2, 1, 3}, {1, 1, 1}}; !slices.Equal(got, want) {
		t.Errorf("%+v", got)
	}
	if !b[3].Start.Equal(at(1000)) || !b[3].End.Equal(at(1245)) || !b[1].End.Equal(at(118)) || b[4].Kind != KindNoSound {
		t.Errorf("%+v", b)
	}
}
