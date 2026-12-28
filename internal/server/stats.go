package server

import (
	"errors"
	"io/fs"
	"net/http"
	"path/filepath"
	"syscall"
)

// statsJSON is what admins see about the installation.
type statsJSON struct {
	Version string `json:"version"`
	// Clips is how many videos are kept, Bytes what they take with their pictures.
	Clips int   `json:"clips"`
	Bytes int64 `json:"bytes"`
	// Free and Total are the space of the disk they lie on; zero when it cannot be read.
	Free  uint64 `json:"free"`
	Total uint64 `json:"total"`
	// KeepDays is after how many days videos go, zero for never.
	KeepDays int `json:"keepDays"`
}

func (s *Server) stats(w http.ResponseWriter, r *http.Request) {
	dir := s.hub.ClipRoot()
	out := statsJSON{Version: s.opt.Version, KeepDays: int(s.hub.KeepClips.Hours() / 24)}
	err := filepath.WalkDir(dir, func(path string, e fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil // nothing recorded yet, or just deleted
		}
		if err != nil || e.IsDir() {
			return err
		}
		info, err := e.Info()
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		out.Bytes += info.Size()
		if filepath.Ext(path) == ".mp4" {
			out.Clips++
		}
		return nil
	})
	if err != nil {
		failErr(w, err)
		return
	}
	var disk syscall.Statfs_t
	if syscall.Statfs(dir, &disk) == nil || syscall.Statfs(filepath.Dir(dir), &disk) == nil {
		out.Free, out.Total = disk.Bavail*uint64(disk.Bsize), disk.Blocks*uint64(disk.Bsize)
	}
	reply(w, out)
}
