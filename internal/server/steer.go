package server

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/tyesty/doggofon/internal/camera"
	"github.com/tyesty/doggofon/internal/steer"
	"github.com/tyesty/doggofon/internal/watch"
)

const (
	// moveFor is how long a camera turns after one call. The interface repeats it while an arrow
	// is held, so a lost connection stops the camera soon.
	moveFor       = 1200 * time.Millisecond
	placeNameSize = 30
)

func (s *Server) steerRoutes(mux *http.ServeMux) {
	with := func(do func(w http.ResponseWriter, r *http.Request, c *steer.Camera) error) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			c, err := s.hub.Steer(r.PathValue("id"))
			if err == nil {
				err = do(w, r, c)
			}
			if err != nil {
				failSteer(w, err)
			}
		}
	}
	done := func(w http.ResponseWriter, err error) error {
		if err == nil {
			w.WriteHeader(http.StatusNoContent)
		}
		return err
	}
	mux.HandleFunc("POST /api/cameras/{id}/move", with(func(w http.ResponseWriter, r *http.Request, c *steer.Camera) error {
		var in struct{ Pan, Tilt float64 }
		if !decode(w, r, &in) {
			return nil
		}
		if math.Abs(in.Pan) > 1 || math.Abs(in.Tilt) > 1 || in.Pan == 0 && in.Tilt == 0 {
			return errBadRequest
		}
		return done(w, c.Move(r.Context(), in.Pan, in.Tilt, moveFor))
	}))
	mux.HandleFunc("POST /api/cameras/{id}/stop", with(func(w http.ResponseWriter, r *http.Request, c *steer.Camera) error {
		return done(w, c.Stop(r.Context()))
	}))
	mux.HandleFunc("GET /api/cameras/{id}/places", with(func(w http.ResponseWriter, r *http.Request, c *steer.Camera) error {
		list, err := c.Places(r.Context())
		if err != nil {
			return err
		}
		type placeJSON struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		}
		out := []placeJSON{}
		for _, p := range list {
			out = append(out, placeJSON(p))
		}
		reply(w, out)
		return nil
	}))
	mux.HandleFunc("POST /api/cameras/{id}/places", with(func(w http.ResponseWriter, r *http.Request, c *steer.Camera) error {
		var in struct{ Name string }
		if !decode(w, r, &in) {
			return nil
		}
		name := strings.TrimSpace(in.Name)
		if name == "" || utf8.RuneCountInString(name) > placeNameSize || strings.ContainsFunc(name, unicode.IsControl) {
			return errPlaceName
		}
		return done(w, c.SavePlace(r.Context(), name))
	}))
	mux.HandleFunc("DELETE /api/cameras/{id}/places/{place}", with(func(w http.ResponseWriter, r *http.Request, c *steer.Camera) error {
		return done(w, c.RemovePlace(r.Context(), r.PathValue("place")))
	}))
	mux.HandleFunc("POST /api/cameras/{id}/places/{place}/go", with(func(w http.ResponseWriter, r *http.Request, c *steer.Camera) error {
		return done(w, c.GoTo(r.Context(), r.PathValue("place")))
	}))
	mux.HandleFunc("POST /api/cameras/{id}/treat", func(w http.ResponseWriter, r *http.Request) {
		// Somebody who closes the page has still thrown the treat, so its answer is awaited.
		if err := s.hub.Treat(context.WithoutCancel(r.Context()), r.PathValue("id")); err != nil {
			failSteer(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	toggle := func(set func(id string, on bool) error) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			var in struct{ On *bool }
			if !decode(w, r, &in) {
				return
			}
			err := errBadRequest
			if in.On != nil {
				err = set(r.PathValue("id"), *in.On)
			}
			if err != nil {
				failSteer(w, err)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		}
	}
	mux.HandleFunc("PUT /api/cameras/{id}/follow", toggle(s.hub.SetFollow))
	mux.HandleFunc("PUT /api/cameras/{id}/test", toggle(s.hub.Test))
}

var (
	errBadRequest = errors.New("bad request")
	errPlaceName  = errors.New("bad name for a place")
)

func failSteer(w http.ResponseWriter, err error) {
	var invalid camera.Invalid
	switch {
	case errors.Is(err, errBadRequest):
		fail(w, http.StatusBadRequest, "bad_request")
	case errors.Is(err, errPlaceName):
		fail(w, http.StatusBadRequest, "place_name")
	case errors.Is(err, watch.ErrNoTreat):
		fail(w, http.StatusConflict, "no_treat")
	case errors.Is(err, watch.ErrTreatSoon):
		fail(w, http.StatusTooManyRequests, "treat_soon")
	case errors.Is(err, camera.ErrUnsure):
		fail(w, http.StatusBadGateway, "treat_unsure")
	case errors.Is(err, steer.ErrCannot):
		fail(w, http.StatusConflict, "cannot_steer")
	case errors.As(err, &invalid):
		slog.Warn("steer", "err", err)
		fail(w, http.StatusBadGateway, string(invalid))
	case errors.Is(err, camera.ErrRefused):
		slog.Warn("steer", "err", err)
		fail(w, http.StatusBadGateway, "camera_refused")
	default:
		failErr(w, err)
	}
}
