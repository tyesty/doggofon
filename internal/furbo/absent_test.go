package furbo

import (
	"io"
	"testing"
)

func TestAnAbsentCameraIsNotAskedForAllTheTime(t *testing.T) {
	d := setup(t, &furboCloud{}, "refuse")
	cam := ready(d)
	first := d.Stream(t.Context(), cam, io.Discard)
	if first == nil {
		t.Fatal("streamed")
	}
	d.Link = []string{"/does/not/exist"} // another attempt would now fail differently
	if again := d.Stream(t.Context(), cam, io.Discard); again == nil || again.Error() != first.Error() {
		t.Errorf("%v instead of %v", again, first)
	}
}
