package server

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// still answers with a small picture from a clip, for lists. It is made when somebody first looks
// at it and lies beside the clip, with which it is deleted.
func (s *Server) still(w http.ResponseWriter, r *http.Request) {
	session, err1 := strconv.ParseInt(r.PathValue("id"), 10, 64)
	event, err2 := strconv.ParseInt(r.PathValue("event"), 10, 64)
	if err1 != nil || err2 != nil {
		fail(w, http.StatusNotFound, "not_found")
		return
	}
	path := s.hub.StillPath(session, event)
	if err := s.makeStill(r.Context(), s.hub.ClipPath(session, event), path); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			fail(w, http.StatusNotFound, "not_found")
			return
		}
		failErr(w, err)
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=86400")
	http.ServeFile(w, r, path)
}

// picture answers with what a camera sees now, small, to choose between cameras.
func (s *Server) picture(w http.ResponseWriter, r *http.Request) {
	raw, err := s.hub.Picture(r.PathValue("id"))
	if err != nil {
		failErr(w, err)
		return
	}
	if raw == nil {
		fail(w, http.StatusNotFound, "not_found")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "image/jpeg")
	w.Write(raw)
}

func (s *Server) makeStill(ctx context.Context, clip, path string) error {
	// One at a time: a page asks for many at once, and watching the dog comes first.
	s.stills.Lock()
	defer s.stills.Unlock()
	if _, err := os.Stat(path); err == nil {
		return nil
	}
	if _, err := os.Stat(clip); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	tmp := path + ".tmp"
	defer os.Remove(tmp)
	// The clip begins a few seconds before the event. A shorter one gives its first picture.
	err := errors.New("still: the clip has no picture")
	for _, at := range []string{"5", "0"} {
		out, failed := exec.CommandContext(ctx, s.ffmpeg, "-hide_banner", "-nostdin", "-v", "error", "-y", "-threads", "1", "-ss", at, "-i", clip,
			"-frames:v", "1", "-vf", "scale='min(960,iw)':-2,format=yuvj420p", "-q:v", "4", "-f", "mjpeg", tmp).CombinedOutput()
		if failed != nil {
			// Past the end of the clip some versions fail instead of writing nothing.
			err = fmt.Errorf("still: %w: %s", failed, strings.TrimSpace(string(out)))
			continue
		}
		if f, err := os.Stat(tmp); err == nil && f.Size() > 0 {
			return os.Rename(tmp, path)
		}
	}
	return err
}
