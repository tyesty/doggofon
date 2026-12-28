// Package cameratest holds the test that every camera driver has to pass, and a simulated
// camera that turns and zooms.
package cameratest

import (
	"context"
	"errors"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/tyesty/doggofon/internal/camera"
	"github.com/tyesty/doggofon/internal/text"
)

// Driver checks what Doggofon relies on. good are entries that have to work, bad those that somebody
// could get wrong.
func Driver(t *testing.T, d camera.Driver, good, bad []camera.Config) {
	t.Helper()
	ctx, info := t.Context(), d.Info()
	if info.Kind == "" || info.Icon == "" {
		t.Errorf("incomplete: %+v", info)
	}
	keys := []string{"camera." + info.Kind}
	for _, f := range info.Fields {
		keys = append(keys, "camera."+info.Kind+"."+f.Key)
		if f.Help {
			keys = append(keys, "camera."+info.Kind+"."+f.Key+".help")
		}
		if (f.Type == camera.Choice) != (len(f.Options) > 0) {
			t.Errorf("field %s: %s with options %v", f.Key, f.Type, f.Options)
		}
	}
	for _, lang := range []string{"de", "en"} {
		for _, k := range keys {
			if !text.Has(lang, k) {
				t.Errorf("no text %s in %s", k, lang)
			}
		}
	}
	for _, c := range good {
		before := maps.Clone(c)
		clean, err := d.Check(ctx, c)
		if err != nil {
			t.Errorf("refused %v: %v", c, err)
			continue
		}
		if !maps.Equal(before, c) {
			t.Error("Check changed what it was given")
		}
		src, err := d.Source(clean)
		if err != nil {
			t.Errorf("no source for %v: %v", c, err)
		}
		if info.Publishes != (src == camera.Source{}) || (src.RTSP != "" && src.File != "") {
			t.Errorf("source %+v, publishes %v", src, info.Publishes)
		}
		if _, ok := d.(camera.Streamer); ok != src.Own {
			t.Errorf("source %+v, streams itself: %v", src, ok)
		}
		if ctl, ok := d.(camera.Controllable); ok {
			control(t, ctl, camera.Camera{ID: "cam_test", Config: clean})
		}
	}
	for _, c := range bad {
		var invalid camera.Invalid
		if _, err := d.Check(ctx, c); !errors.As(err, &invalid) {
			t.Errorf("%v: %v instead of a wrong entry", c, err)
		}
	}
}

func control(t *testing.T, d camera.Controllable, c camera.Camera) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	ctl, err := d.Control(ctx, c)
	if err != nil {
		t.Errorf("control: %v", err)
		return
	}
	if can, ok := d.Can(c.Config); !ok || can != (camera.Can{Move: ctl.Move != nil, Places: ctl.Presets != nil}) {
		t.Errorf("known: %v, %+v, but the camera offers %+v", ok, can, ctl)
	}
	if m := ctl.Move; m != nil {
		for _, v := range [][2]float64{{1, 0}, {-1, 0}, {0, 1}, {0, -1}, {0.3, -0.3}} {
			if err := m.Move(ctx, v[0], v[1], 100*time.Millisecond); err != nil {
				t.Errorf("move %v: %v", v, err)
			}
		}
		// Stopping a camera that stands still is fine.
		for range 2 {
			if err := m.Stop(ctx); err != nil {
				t.Errorf("stop: %v", err)
			}
		}
	}
	if z := ctl.Zoom; z != nil {
		from, to, err := z.Limits(ctx)
		if err != nil || from <= 0 || from > 1 || to < 1 {
			t.Errorf("zoom from %v to %v: %v", from, to, err)
		}
		for _, f := range []float64{from, to, to + 100, 0, 1} {
			if err := z.Zoom(ctx, f); err != nil {
				t.Errorf("zoom %v: %v", f, err)
			}
		}
	}
	if p := ctl.Presets; p != nil {
		list, err := p.List(ctx)
		if err != nil {
			t.Errorf("presets: %v", err)
		}
		for _, v := range list {
			if v.ID == "" || v.Name == "" {
				t.Errorf("preset %+v", v)
			}
			if err := p.GoTo(ctx, v.ID); err != nil {
				t.Errorf("go to %s: %v", v.Name, err)
			}
		}
		const name = "Körbchen & <Decke>"
		if err := p.Save(ctx, name); err != nil {
			t.Errorf("save: %v", err)
		}
		more, _ := p.List(ctx)
		i := slices.IndexFunc(more, func(v camera.Preset) bool { return v.Name == name })
		if i < 0 || len(more) != len(list)+1 {
			t.Errorf("not saved: %v", more)
		} else if err := p.Remove(ctx, more[i].ID); err != nil {
			t.Errorf("remove: %v", err)
		}
		if again, _ := p.List(ctx); len(again) != len(list) {
			t.Errorf("not removed: %v", again)
		}
		if p.GoTo(ctx, "no such place") == nil {
			t.Error("went to a place that does not exist")
		}
	}
}
