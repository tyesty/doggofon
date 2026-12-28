package server

import (
	"os"
	"slices"
	"strings"
	"time"

	"github.com/tyesty/doggofon/internal/camera"
	"github.com/tyesty/doggofon/internal/store"
	"github.com/tyesty/doggofon/internal/watch"
)

// cameraPart is what one camera contributed to a session.
type cameraPart struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Kind is empty when the camera was removed before Doggofon kept it.
	Kind     string      `json:"kind"`
	KindName string      `json:"kindName"`
	Icon     camera.Icon `json:"icon"`
	// Signal is the share of time with picture and sound; Missing the rest in seconds.
	Signal  int `json:"signal"`
	Missing int `json:"missing"`
	Events  int `json:"events"`
}

type detailsJSON struct {
	Cameras []cameraPart `json:"cameras"`
	Clips   int          `json:"clips"`
	Bytes   int64        `json:"bytes"`
	// Kept is how many clips stay because they carry a label; Until is when the others go.
	Kept  int        `json:"kept"`
	Until *time.Time `json:"until"`
}

func (s *Server) details(v store.Session, events []store.Event, lang string) (detailsJSON, error) {
	d := detailsJSON{Cameras: []cameraPart{}}
	cameras, err := s.db.SessionCameraList(v.ID)
	if err != nil {
		return d, err
	}
	end := v.End
	if end.IsZero() {
		end = time.Now()
	}
	for _, c := range cameras {
		p := cameraPart{ID: c.ID, Name: c.Name, Kind: c.Kind, KindName: cameraKind(lang, c.Kind), Icon: s.opt.Cameras.Info(c.Kind).Icon}
		var gaps []watch.Span
		for _, e := range events {
			switch {
			case e.CameraID != c.ID:
			case watch.IsGap(e.Kind):
				gaps = append(gaps, watch.Span{Start: e.Start, End: e.End})
			default:
				p.Events++
			}
		}
		p.Signal, p.Missing = watch.Signal(v.Start, end, gaps)
		d.Cameras = append(d.Cameras, p)
	}
	slices.SortFunc(d.Cameras, func(a, b cameraPart) int { return strings.Compare(a.Name, b.Name) })
	for _, e := range events {
		if !e.Clip {
			continue
		}
		d.Clips++
		if len(e.Labels) > 0 {
			d.Kept++
		}
		if f, err := os.Stat(s.hub.ClipPath(v.ID, e.ID)); err == nil {
			d.Bytes += f.Size()
		}
	}
	if s.hub.KeepClips > 0 && d.Clips > d.Kept && !v.End.IsZero() {
		until := v.End.Add(s.hub.KeepClips)
		d.Until = &until
	}
	return d, nil
}
