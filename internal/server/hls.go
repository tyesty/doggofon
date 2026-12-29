package server

import (
	"io"
	"net/http"
	"os"
	"time"
)

// playlist and segment serve the live picture to players without WebRTC, some seconds late.
func (s *Server) playlist(w http.ResponseWriter, r *http.Request) {
	list := ""
	if c := s.hub.Reader(r.PathValue("id")); c != nil {
		list = c.Playlist("live/", time.Now())
	}
	if list == "" {
		fail(w, http.StatusNotFound, "no_stream")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
	io.WriteString(w, list)
}

func (s *Server) segment(w http.ResponseWriter, r *http.Request) {
	path := ""
	if c := s.hub.Reader(r.PathValue("id")); c != nil {
		path = c.SegmentPath(r.PathValue("segment"))
	}
	if _, err := os.Stat(path); err != nil {
		fail(w, http.StatusNotFound, "not_found")
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Type", "video/mp2t")
	http.ServeFile(w, r, path)
}
