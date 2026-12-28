package server

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ICE tells viewers and filming phones how to reach Doggofon from another network. Live video does
// not go through the web address: both ends find each other with STUN, and where a network does
// not allow that, a TURN relay passes the encrypted video on.
type ICE struct {
	// STUN are addresses like "stun:stun.example.com:3478"; empty keeps live video in the home network.
	STUN []string
	// Turn is a relay of one's own.
	Turn Turn
	// TurnKey and TurnToken belong to a TURN key of Cloudflare Realtime, another way to a relay.
	TurnKey, TurnToken string

	base string // for tests
	mu   sync.Mutex
	list []json.RawMessage
	next time.Time
}

// Turn is a TURN server such as coturn. It takes either a fixed login or a secret it shares with
// Doggofon, from which every viewer gets a login that expires (coturn: use-auth-secret).
type Turn struct {
	URLs                   []string // like "turn:turn.example.com:3478"
	User, Password, Secret string
}

// Check finds mistakes at the start; a browser shows no live video at all with a wrong entry.
func (t Turn) Check() error {
	if len(t.URLs) == 0 {
		if t.User != "" || t.Password != "" || t.Secret != "" {
			return errors.New("DOGGOFON_TURN_URL is missing, for example turn:turn.example.com:3478")
		}
		return nil
	}
	for _, u := range t.URLs {
		scheme, host, _ := strings.Cut(u, ":")
		if (scheme != "turn" && scheme != "turns") || host == "" || strings.HasPrefix(host, "/") {
			return errors.New("DOGGOFON_TURN_URL must look like turn:turn.example.com:3478")
		}
	}
	if t.Secret == "" && (t.User == "" || t.Password == "") {
		return errors.New("DOGGOFON_TURN_URL needs DOGGOFON_TURN_SECRET, or DOGGOFON_TURN_USER and DOGGOFON_TURN_PASSWORD")
	}
	return nil
}

func (t Turn) server(now time.Time) json.RawMessage {
	user, password := t.User, t.Password
	if t.Secret != "" {
		user = strconv.FormatInt(now.Add(turnLife).Unix(), 10) + ":doggofon"
		mac := hmac.New(sha1.New, []byte(t.Secret)) // SHA-1 is what TURN servers expect
		mac.Write([]byte(user))
		password = base64.StdEncoding.EncodeToString(mac.Sum(nil))
	}
	b, _ := json.Marshal(map[string]any{"urls": t.URLs, "username": user, "credential": password})
	return b
}

const (
	turnLife  = 24 * time.Hour // how long a relay login is valid
	turnFresh = 12 * time.Hour // how long Doggofon hands out the same one
	turnRetry = time.Minute
)

// Servers lists what a browser or the app puts into its peer connection. A relay that cannot be
// asked is left out: the direct way may work without it.
func (i *ICE) Servers(ctx context.Context) []json.RawMessage {
	out := []json.RawMessage{}
	if len(i.STUN) > 0 {
		b, _ := json.Marshal(map[string]any{"urls": i.STUN})
		out = append(out, b)
	}
	if len(i.Turn.URLs) > 0 {
		out = append(out, i.Turn.server(time.Now()))
	}
	if i.TurnKey == "" || i.TurnToken == "" {
		return out
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	if time.Now().After(i.next) {
		list, err := i.relay(ctx)
		i.next = time.Now().Add(turnFresh)
		if err != nil {
			slog.Warn("turn relay", "err", err)
			i.next = time.Now().Add(turnRetry)
		}
		i.list = list
	}
	return append(out, i.list...)
}

func (i *ICE) relay(ctx context.Context) ([]json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	base := i.base
	if base == "" {
		base = "https://rtc.live.cloudflare.com"
	}
	body, _ := json.Marshal(map[string]any{"ttl": int(turnLife / time.Second)})
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/v1/turn/keys/"+i.TurnKey+"/credentials/generate-ice-servers", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	r.Header.Set("Authorization", "Bearer "+i.TurnToken)
	r.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		return nil, fmt.Errorf("status %d", res.StatusCode)
	}
	var in struct {
		IceServers []json.RawMessage `json:"iceServers"`
	}
	err = json.NewDecoder(io.LimitReader(res.Body, 1<<16)).Decode(&in)
	return in.IceServers, err
}

func (s *Server) ice(w http.ResponseWriter, r *http.Request) {
	list := []json.RawMessage{}
	if s.opt.ICE != nil {
		list = s.opt.ICE.Servers(r.Context())
	}
	w.Header().Set("Cache-Control", "no-store")
	reply(w, map[string]any{"iceServers": list})
}
