package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/tyesty/doggofon/internal/push"
	"github.com/tyesty/doggofon/internal/text"
)

// SettingRelay is the access key with which Doggofon gets tokens for Apple's push service.
const SettingRelay = "push_access"

type pushJSON struct {
	// Own is set when Doggofon signs with a key of its own and needs no relay.
	Own bool `json:"own"`
	Set bool `json:"set"`
	// Sent is when the last notification went out, since the start.
	Sent *time.Time `json:"sent"`
	// Problem is an error code, "" when all is well.
	Problem string `json:"problem"`
}

func pushProblem(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, push.ErrOff):
		return "push_off"
	case errors.Is(err, push.ErrAccess):
		return "bad_request"
	case errors.Is(err, push.ErrUnknown):
		return "push_unknown"
	case errors.Is(err, push.ErrRefused):
		return "push_refused"
	case errors.Is(err, push.ErrUnreachable):
		return "push_unreachable"
	case errors.Is(err, push.ErrBusy):
		return "push_busy"
	case errors.Is(err, push.ErrProof):
		return "push_proof"
	}
	return "push_failed"
}

func (s *Server) pushRoutes(mux *http.ServeMux) {
	if s.opt.Notifier == nil {
		return
	}
	mux.HandleFunc("GET /api/push", func(w http.ResponseWriter, _ *http.Request) {
		out := pushJSON{Own: s.opt.Relay == nil, Set: true}
		if s.opt.Relay != nil {
			out.Set, out.Problem = !s.opt.Relay.Missing(), pushProblem(s.opt.Relay.Problem())
		}
		n := s.opt.Notifier
		n.mu.Lock()
		if !n.sent.IsZero() {
			at := n.sent
			out.Sent = &at
		}
		n.mu.Unlock()
		reply(w, out)
	})
	mux.HandleFunc("POST /api/push/test", s.testPush)
	if s.opt.Relay != nil {
		mux.HandleFunc("POST /api/push/join", s.joinPush)
	}
	if s.relays() {
		mux.HandleFunc("GET /api/servers", s.servers)
		mux.HandleFunc("GET /api/servers/joining", s.joining)
		mux.HandleFunc("PUT /api/servers/joining", s.joining)
		mux.HandleFunc("PUT /api/servers/{id}", s.servers)
		mux.HandleFunc("DELETE /api/servers/{id}", s.servers)
	}
}

// pushMissing tells the app that this server still needs somebody who introduces it to the relay.
func (s *Server) pushMissing() bool { return s.opt.Relay != nil && s.opt.Relay.Missing() }

// joinPush introduces this server to the relay. The app knows where that is and brings Apple's word
// that it is genuine.
func (s *Server) joinPush(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Relay string
		push.Proof
	}
	if !decode(w, r, &in) {
		return
	}
	s.introducing.Lock() // two devices of the same person may come at once
	defer s.introducing.Unlock()
	if s.opt.Relay.Missing() {
		key, err := s.opt.Relay.Join(r.Context(), in.Relay, in.Proof)
		if err != nil {
			slog.Warn("push relay", "err", err)
			fail(w, http.StatusBadGateway, pushProblem(err))
			return
		}
		if err := s.db.SetSetting(SettingRelay, key); err != nil {
			failErr(w, err)
			return
		}
		if err := s.opt.Relay.SetAccess(key); err != nil {
			failErr(w, err)
			return
		}
		slog.Info("push relay joined", "relay", in.Relay)
		_, _, _ = s.opt.Relay.Token(r.Context()) // ready for the first notification; a problem shows on the page
	}
	w.WriteHeader(http.StatusNoContent)
}

// testPush sends a notification to the devices of whoever asks for it, and to nobody else.
func (s *Server) testPush(w http.ResponseWriter, r *http.Request) {
	devices, err := s.db.Devices("")
	if err != nil {
		failErr(w, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	me := s.opt.Auth.User(r)
	sent, failed := 0, error(nil)
	for _, d := range devices {
		if me == nil || me.Subject == "" || d.Owner != me.Subject {
			continue
		}
		alert := map[string]any{"title": text.Get(d.Lang, "push.test"), "body": text.Get(d.Lang, "push.testText")}
		err := s.opt.Notifier.deliver(ctx, d, push.Message{Kind: "alert", Collapse: "test", Payload: map[string]any{"aps": map[string]any{"alert": alert, "sound": "default"}}})
		switch {
		case err == nil:
			sent++
		case !errors.Is(err, push.ErrGone):
			failed = err
		}
	}
	switch {
	case sent > 0:
		reply(w, map[string]int{"sent": sent})
	case failed != nil:
		fail(w, http.StatusBadGateway, pushProblem(failed))
	default:
		fail(w, http.StatusConflict, "push_no_device")
	}
}

// relays tells whether the servers of a relay are managed here.
func (s *Server) relays() bool { return s.opt.RelayURL != "" && s.opt.RelaySecret != "" }

var relayClient = &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

// servers passes a request on to the relay, which keeps the list.
func (s *Server) servers(w http.ResponseWriter, r *http.Request) {
	path := "/servers"
	if id := r.PathValue("id"); id != "" {
		path += "/" + url.PathEscape(id)
	}
	var in struct {
		Blocked bool `json:"blocked"`
	}
	if r.Method == http.MethodPut {
		if decode(w, r, &in) {
			s.passOn(w, r, path, in)
		}
		return
	}
	s.passOn(w, r, path, nil)
}

// joining tells whether the relay lets new servers in, and changes it.
func (s *Server) joining(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Open *bool `json:"open"`
	}
	if r.Method == http.MethodPut {
		if !decode(w, r, &in) {
			return
		}
		if in.Open == nil {
			fail(w, http.StatusBadRequest, "bad_request")
			return
		}
		s.passOn(w, r, "/joining", in)
		return
	}
	s.passOn(w, r, "/joining", nil)
}

func (s *Server) passOn(w http.ResponseWriter, r *http.Request, path string, body any) {
	raw, err := s.askRelay(r.Context(), r.Method, path, body)
	switch {
	case err != nil:
		slog.Error("push relay", "err", err)
		fail(w, http.StatusBadGateway, "relay_unreachable")
	case raw == nil:
		w.WriteHeader(http.StatusNoContent)
	default:
		reply(w, raw)
	}
}

// askRelay talks to the relay that is managed here; an empty answer is nil.
func (s *Server) askRelay(ctx context.Context, method, path string, body any) (json.RawMessage, error) {
	var in io.Reader = http.NoBody
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		in = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, s.opt.RelayURL+path, in)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+s.opt.RelaySecret)
	req.Header.Set("User-Agent", "Doggofon")
	resp, err := relayClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNoContent {
		return nil, nil
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK || !json.Valid(raw) {
		return nil, fmt.Errorf("status %d", resp.StatusCode)
	}
	return raw, nil
}

// GuardRelay tells the admins, once a day at most, when unusually many servers join the relay
// that is managed here. They can then shut its door.
func (s *Server) GuardRelay(ctx context.Context) {
	if !s.relays() {
		return
	}
	var told time.Time
	for tick := time.NewTicker(15 * time.Minute); ; {
		if time.Since(told) > 24*time.Hour && s.checkJoining(ctx) {
			told = time.Now()
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (s *Server) checkJoining(ctx context.Context) bool {
	raw, err := s.askRelay(ctx, http.MethodGet, "/joining", nil)
	if err != nil {
		slog.Warn("push relay", "err", err)
		return false
	}
	var now struct {
		Unusual bool
		Today   int
	}
	if json.Unmarshal(raw, &now) != nil || !now.Unusual {
		return false
	}
	slog.Warn("many new servers at the push relay", "today", now.Today)
	s.opt.Notifier.tellAdmins(ctx, func(lang string) push.Message {
		alert := map[string]any{"title": text.Get(lang, "push.joins"), "body": text.Get(lang, "push.joinsText", now.Today)}
		return push.Message{Kind: "alert", Collapse: "joins", Payload: map[string]any{"aps": map[string]any{"alert": alert, "sound": "default"}}}
	})
	return true
}
