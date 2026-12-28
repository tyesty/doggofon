package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/tyesty/doggofon/internal/store"
	"github.com/tyesty/doggofon/internal/watch"
)

const (
	maxVoice      = 8 << 20 // bytes of an upload
	voiceSeconds  = 60
	maxVoices     = 20
	minVoice      = 500 * time.Millisecond
	voiceFormats  = "mov,mp4,matroska,webm,ogg,wav,aac,mp3" // what browsers and phones record
	callsKeepOpen = 20 * time.Second
)

type voiceJSON struct {
	ID      int64   `json:"id"`
	Name    string  `json:"name"`
	Seconds float64 `json:"seconds"`
}

func (s *Server) voicePath(id int64) string {
	return filepath.Join(s.voices, fmt.Sprintf("%d.m4a", id))
}

func (s *Server) soothe(w http.ResponseWriter, r *http.Request) {
	list, err := s.db.Voices()
	if err != nil {
		failErr(w, err)
		return
	}
	out := struct {
		watch.Soothe
		Voices []voiceJSON `json:"voices"`
	}{s.hub.Soothe(), []voiceJSON{}}
	for _, v := range list {
		out.Voices = append(out.Voices, voiceJSON{v.ID, v.Name, v.Length.Seconds()})
	}
	reply(w, out)
}

func (s *Server) hasVoice(id int64) (bool, error) {
	list, err := s.db.Voices()
	for _, v := range list {
		if v.ID == id {
			return true, err
		}
	}
	return false, err
}

func (s *Server) setSoothe(w http.ResponseWriter, r *http.Request) {
	var in watch.Soothe
	if !decode(w, r, &in) {
		return
	}
	ok, err := s.hasVoice(in.Voice)
	if err != nil {
		failErr(w, err)
		return
	}
	if !ok && (in.Auto || in.Voice != 0) {
		fail(w, http.StatusBadRequest, "voice_required")
		return
	}
	if err := s.hub.SetSoothe(in); err != nil {
		failErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// addVoice takes a recording as the body and its name as a parameter.
func (s *Server) addVoice(w http.ResponseWriter, r *http.Request) {
	name, err := tidy(r.URL.Query().Get("name"), maxLabel)
	if err != nil || name == "" {
		fail(w, http.StatusBadRequest, "voice_name")
		return
	}
	list, err := s.db.Voices()
	if err != nil {
		failErr(w, err)
		return
	}
	if len(list) >= maxVoices {
		fail(w, http.StatusConflict, "voices_full")
		return
	}
	id, err := s.saveVoice(r.Context(), name, http.MaxBytesReader(w, r.Body, maxVoice))
	switch {
	case errors.Is(err, errVoice):
		slog.Info("voice", "err", err)
		fail(w, http.StatusBadRequest, "bad_voice")
		return
	case err != nil:
		failErr(w, err)
		return
	}
	// The first one is what people want to play.
	if len(list) == 0 {
		if err := s.hub.SetSoothe(watch.Soothe{Voice: id}); err != nil {
			failErr(w, err)
			return
		}
	}
	reply(w, map[string]int64{"id": id})
}

var errVoice = errors.New("no usable recording")

// saveVoice converts a recording to one format that every device plays, at an even loudness.
func (s *Server) saveVoice(ctx context.Context, name string, in io.Reader) (int64, error) {
	if err := os.MkdirAll(s.voices, 0o700); err != nil {
		return 0, err
	}
	dir, err := os.MkdirTemp(s.voices, "new-")
	if err != nil {
		return 0, err
	}
	defer os.RemoveAll(dir)
	raw, out := filepath.Join(dir, "in"), filepath.Join(dir, "out.m4a")
	f, err := os.OpenFile(raw, os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return 0, err
	}
	_, err = io.Copy(f, in)
	if err := errors.Join(err, f.Close()); err != nil {
		return 0, errors.Join(errVoice, err)
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	// Only plain recordings are read, no playlists that point somewhere else.
	cmd := exec.CommandContext(ctx, s.ffmpeg, "-hide_banner", "-nostdin", "-v", "error", "-protocol_whitelist", "file", "-format_whitelist", voiceFormats, "-i", raw,
		"-map", "0:a:0", "-t", strconv.Itoa(voiceSeconds), "-ac", "1", "-ar", "44100", "-af", "loudnorm=I=-16:TP=-1.5", "-c:a", "aac", "-b:a", "96k", "-map_metadata", "-1", "-movflags", "+faststart", out,
		"-map", "0:a:0", "-t", strconv.Itoa(voiceSeconds), "-ac", "1", "-ar", "8000", "-f", "s16le", "pipe:1")
	var pcm, problem bytes.Buffer
	cmd.Stdout, cmd.Stderr = &pcm, &problem
	if err := cmd.Run(); err != nil {
		return 0, fmt.Errorf("%w: %w: %s", errVoice, err, strings.TrimSpace(problem.String()))
	}
	length := time.Duration(pcm.Len()) * time.Second / (2 * 8000)
	if length < minVoice {
		return 0, fmt.Errorf("%w: only %s", errVoice, length)
	}
	id, err := s.db.AddVoice(name, length)
	if err != nil {
		return 0, err
	}
	if err := os.Rename(out, s.voicePath(id)); err != nil {
		return 0, errors.Join(err, s.db.DeleteVoice(id))
	}
	return id, nil
}

func (s *Server) deleteVoice(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("voice"), 10, 64)
	if err := s.db.DeleteVoice(id); err != nil {
		failErr(w, err)
		return
	}
	if err := os.Remove(s.voicePath(id)); err != nil {
		slog.Error("voice", "err", err)
	}
	if s.hub.Soothe().Voice == id {
		if err := s.hub.SetSoothe(watch.Soothe{}); err != nil {
			failErr(w, err)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) voice(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("voice"), 10, 64)
	if err != nil {
		fail(w, http.StatusNotFound, "not_found")
		return
	}
	// A filming device only gets what it is asked to play right now.
	if camera := r.PathValue("id"); camera != "" && !s.signedIn(r) && s.hub.Called(camera) != id {
		fail(w, http.StatusNotFound, "not_found")
		return
	}
	w.Header().Set("Content-Type", "audio/mp4")
	w.Header().Set("Cache-Control", "private, max-age=86400")
	http.ServeFile(w, r, s.voicePath(id))
}

func (s *Server) play(w http.ResponseWriter, r *http.Request) {
	var in struct{ Voice int64 }
	if !decode(w, r, &in) {
		return
	}
	if err := s.hub.Play(r.PathValue("id"), in.Voice); err != nil {
		failErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// calls tells a filming device what it has to play, for as long as it listens.
func (s *Server) calls(w http.ResponseWriter, r *http.Request) {
	ch, gone, err := s.hub.Speaker(r.PathValue("id"))
	if err != nil {
		failErr(w, err)
		return
	}
	defer gone()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	rc := http.NewResponseController(w)
	line := ": ready\n\n"
	for {
		_ = rc.SetWriteDeadline(time.Now().Add(10 * time.Second))
		if _, err := io.WriteString(w, line); err != nil || rc.Flush() != nil {
			return
		}
		select {
		case <-r.Context().Done():
			return
		case id := <-ch:
			line = fmt.Sprintf("data: {\"voice\":%d}\n\n", id)
		case <-time.After(callsKeepOpen):
			if !s.stillIn(r) {
				return
			}
			line = ": still there\n\n"
		}
	}
}

func (s *Server) mcpSoothe(in mcpArgs) (string, error) {
	list, err := s.db.Voices()
	if err != nil {
		return "", err
	}
	var pick *store.Voice
	for i, v := range list {
		if in.Name != "" && strings.EqualFold(v.Name, strings.TrimSpace(in.Name)) || in.Name == "" && v.ID == s.hub.Soothe().Voice {
			pick = &list[i]
		}
	}
	if pick == nil && in.Name == "" && len(list) > 0 {
		pick = &list[0]
	}
	if pick == nil {
		names := []string{}
		for _, v := range list {
			names = append(names, strconv.Quote(v.Name))
		}
		return "", fmt.Errorf("there is no such recording; recorded so far: %s", strings.Join(names, ", "))
	}
	if err := s.hub.Play("", pick.ID); err != nil {
		return "", err
	}
	return fmt.Sprintf("Playing %q, %s.", pick.Name, pick.Length.Round(time.Second)), nil
}
