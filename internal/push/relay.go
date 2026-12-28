package push

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Problems with a relay that people can do something about.
var (
	ErrOff         = errors.New("push: not set up")
	ErrAccess      = errors.New("push: not an access key")
	ErrUnknown     = errors.New("push: the relay does not know the access key")
	ErrRefused     = errors.New("push: the relay has blocked this server")
	ErrUnreachable = errors.New("push: the relay does not answer")
)

const (
	// Apple accepts a token for an hour; the relay makes a new one after 30 minutes.
	renewAfter = 31 * time.Minute
	tokenLasts = 55 * time.Minute
	// lookEvery is how often a token is renewed ahead of time. It outlives an outage of the relay
	// that is shorter than what is left of it.
	lookEvery = 5 * time.Minute
)

// An access key names the relay: dgf_<secret>@<host>.
var (
	access = regexp.MustCompile(`^(dgf_[A-Za-z0-9_-]{43})@([a-z0-9](?:[a-z0-9.-]*[a-z0-9])?(?::\d{1,5})?)$`)
	host   = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9.-]*[a-z0-9])?(?::\d{1,5})?$`)
	code   = regexp.MustCompile(`^[A-Za-z0-9_-]{16,100}$`)
)

// Relay gets provider tokens from somebody who has the app maker's key. Notifications still
// go straight to Apple; the relay never sees them.
type Relay struct {
	HTTP *http.Client
	// Name is what the relay's list calls this server.
	Name func() string

	mu     sync.Mutex
	access string
	token  string
	topic  string
	made   time.Time
	err    error
	tried  time.Time
}

func NewRelay() *Relay {
	return &Relay{Name: func() string { return "" }, HTTP: &http.Client{Timeout: 10 * time.Second,
		// The key is only meant for this address.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

// SetAccess changes the access key; empty switches notifications off.
func (r *Relay) SetAccess(key string) error {
	if key != "" && !access.MatchString(key) {
		return ErrAccess
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.access, r.token, r.err, r.tried = key, "", nil, time.Time{}
	return nil
}

// Missing tells whether this server still has to introduce itself to a relay.
func (r *Relay) Missing() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.access == "" || errors.Is(r.err, ErrUnknown)
}

// Join introduces this server with the code that is part of the app and returns its access key.
func (r *Relay) Join(ctx context.Context, at, with string) (string, error) {
	if !host.MatchString(at) || !code.MatchString(with) {
		return "", ErrAccess
	}
	var out struct{ Key string }
	if err := r.ask(ctx, at, "/join", with, &out); err != nil {
		return "", err
	}
	if parts := access.FindStringSubmatch(out.Key); parts == nil || parts[2] != at {
		return "", fmt.Errorf("%w: no usable key", ErrUnreachable)
	}
	return out.Key, nil
}

// Problem is why the last attempt failed, nil when all is well.
func (r *Relay) Problem() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.err
}

// Token implements Signer.
func (r *Relay) Token(ctx context.Context) (string, string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.access == "" {
		return "", "", ErrOff
	}
	age := time.Since(r.made)
	// While the relay is away, the token that is left does, and not every message asks again.
	if r.token == "" || age > renewAfter && (r.err == nil || time.Since(r.tried) > time.Minute) || age > tokenLasts {
		r.tried = time.Now()
		token, topic, old, err := r.fetch(ctx, r.access)
		r.err = err
		switch {
		case err == nil:
			r.token, r.topic, r.made = token, topic, time.Now().Add(-old)
		case errors.Is(err, ErrRefused), errors.Is(err, ErrUnknown):
			r.token = ""
		}
	}
	if r.token == "" || time.Since(r.made) > tokenLasts {
		return "", "", r.err
	}
	return r.token, r.topic, nil
}

func (r *Relay) fetch(ctx context.Context, key string) (token, topic string, age time.Duration, err error) {
	parts := access.FindStringSubmatch(key)
	if parts == nil {
		return "", "", 0, ErrAccess
	}
	var out struct {
		Token, Topic string
		Age          int
	}
	if err := r.ask(ctx, parts[2], "/token", parts[1], &out); err != nil {
		return "", "", 0, err
	}
	if out.Token == "" || out.Topic == "" || out.Age < 0 {
		return "", "", 0, fmt.Errorf("%w: no usable token", ErrUnreachable)
	}
	return out.Token, out.Topic, time.Duration(out.Age) * time.Second, nil
}

func (r *Relay) ask(ctx context.Context, at, path, secret string, out any) error {
	scheme := "https"
	if name, _, _ := strings.Cut(at, ":"); name == "localhost" || name == "127.0.0.1" {
		scheme = "http" // stays on this machine
	}
	body, _ := json.Marshal(map[string]string{"name": r.Name()})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, scheme+"://"+at+path, bytes.NewReader(body))
	if err != nil {
		return ErrAccess
	}
	req.Header.Set("Authorization", "Bearer "+secret)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Doggofon")
	resp, err := r.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUnreachable, err)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
		if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<10)).Decode(out); err != nil {
			return fmt.Errorf("%w: %w", ErrUnreachable, err)
		}
		return nil
	case http.StatusUnauthorized:
		return ErrUnknown
	case http.StatusForbidden:
		return ErrRefused
	}
	return fmt.Errorf("%w: status %d", ErrUnreachable, resp.StatusCode)
}

// Run renews the token ahead of time until the context ends.
func (r *Relay) Run(ctx context.Context) {
	for tick := time.NewTicker(lookEvery); ; {
		had := r.Problem()
		if _, _, err := r.Token(ctx); err != nil && !errors.Is(err, ErrOff) && had == nil {
			slog.Warn("push relay", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
