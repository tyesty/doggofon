package cameratest

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/tyesty/doggofon/internal/camera"
)

// Sim is a camera that only exists here. It stands in a room given in degrees and turns at a
// real speed, so following the dog can be tested without a motor.
type Sim struct {
	// Now replaces the clock.
	Now func() time.Time

	mu              sync.Mutex
	pan, tilt, zoom float64
	vPan, vTilt     float64
	since, until    time.Time
	places          []simPlace
	calls           int
}

type simPlace struct {
	camera.Preset
	pan, tilt float64
}

const (
	simWidth, simHeight = 90.0, 50.0 // degrees in the picture
	simSpeed            = 60.0       // degrees a second
	simPan, simTilt     = 170.0, 45.0
	simZoom             = 4.0
)

// NewSim is a camera that looks straight ahead.
func NewSim() *Sim {
	return &Sim{Now: time.Now, zoom: 1, places: []simPlace{{camera.Preset{ID: "1", Name: "Door"}, 0, 0}, {camera.Preset{ID: "2", Name: "Sofa"}, -80, -10}}, calls: 10}
}

func (s *Sim) Info() camera.Info {
	return camera.Info{Kind: "rtsp", Icon: camera.IconCamera}
}

func (s *Sim) Check(context.Context, camera.Config) (camera.Config, error) {
	return camera.Config{}, nil
}

func (s *Sim) Source(camera.Config) (camera.Source, error) {
	return camera.Source{RTSP: "rtsp://camera.invalid/sim"}, nil
}

func (s *Sim) Can(camera.Config) (camera.Can, bool) {
	return camera.Can{Move: true, Places: true}, true
}

func (s *Sim) Control(context.Context, camera.Camera) (camera.Control, error) {
	return camera.Control{Move: s, Zoom: s, Presets: s}, nil
}

// settle moves on to the present; the caller holds the lock.
func (s *Sim) settle() {
	now := s.Now()
	end := now
	if end.After(s.until) {
		end = s.until
	}
	if d := end.Sub(s.since).Seconds(); d > 0 {
		s.pan = clamp(s.pan+s.vPan*simSpeed*d, -simPan, simPan)
		s.tilt = clamp(s.tilt+s.vTilt*simSpeed*d, -simTilt, simTilt)
	}
	s.since = now
}

func (s *Sim) Move(_ context.Context, pan, tilt float64, d time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.settle()
	s.vPan, s.vTilt, s.until = clamp(pan, -5, 5), clamp(tilt, -5, 5), s.since.Add(d) // faster than any real one
	return nil
}

func (s *Sim) Stop(ctx context.Context) error { return s.Move(ctx, 0, 0, 0) }

func (s *Sim) Limits(context.Context) (from, to float64, err error) { return 1, simZoom, nil }

func (s *Sim) Zoom(_ context.Context, factor float64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.zoom = clamp(factor, 1, simZoom)
	return nil
}

func (s *Sim) List(context.Context) ([]camera.Preset, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := []camera.Preset{}
	for _, p := range s.places {
		list = append(list, p.Preset)
	}
	return list, nil
}

func (s *Sim) Save(_ context.Context, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.settle()
	s.calls++
	s.places = append(s.places, simPlace{camera.Preset{ID: strconv.Itoa(s.calls), Name: name}, s.pan, s.tilt})
	return nil
}

func (s *Sim) Remove(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := len(s.places)
	s.places = slices.DeleteFunc(s.places, func(p simPlace) bool { return p.ID == id })
	if len(s.places) == n {
		return errPlace
	}
	return nil
}

var errPlace = errors.New("no such place")

// At is where the camera looks, in degrees.
func (s *Sim) At() (pan, tilt float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.settle()
	return s.pan, s.tilt
}

func (s *Sim) GoTo(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.places, func(p simPlace) bool { return p.ID == id })
	if i < 0 {
		return errPlace
	}
	s.settle()
	s.pan, s.tilt, s.vPan, s.vTilt = s.places[i].pan, s.places[i].tilt, 0, 0
	return nil
}

// See tells where something in the room is in the picture, 0..1 from the top left corner, and
// whether it is in it at all.
func (s *Sim) See(pan, tilt float64) (x, y float64, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.settle()
	x = 0.5 + (pan-s.pan)/simWidth*s.zoom
	y = 0.5 - (tilt-s.tilt)/simHeight*s.zoom
	return x, y, x >= 0 && x < 1 && y >= 0 && y < 1
}

func clamp(v, from, to float64) float64 { return max(from, min(v, to)) }
