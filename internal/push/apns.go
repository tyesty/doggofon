// Package push sends notifications to the Doggofon app through Apple's push
// service (APNs), signed with a token key (.p8) from the Apple developer account.
package push

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"sync"
	"time"
)

// Config is the APNs token key and the app it signs for.
type Config struct {
	Key    string // the .p8 file's PEM text
	KeyID  string
	TeamID string
	Topic  string // the app's bundle id
}

// ErrGone means the device token is no longer valid; the caller forgets it.
var ErrGone = errors.New("push: device token no longer valid")

// Signer vouches for the app's maker, either with their key or with tokens of a relay.
type Signer interface {
	// Token returns the provider token and the topic, the app's bundle id.
	Token(ctx context.Context) (token, topic string, err error)
}

// Client sends to APNs.
type Client struct {
	HTTP *http.Client
	// Host replaces Apple's address in tests.
	Host string
}

func New() *Client {
	return &Client{HTTP: &http.Client{Timeout: 15 * time.Second}}
}

// Key signs with the maker's own key; a token is reused for 50 minutes, as Apple asks.
type Key struct {
	cfg Config
	key *ecdsa.PrivateKey

	mu    sync.Mutex
	token string
	made  time.Time
}

// NewKey reads the key of the config.
func NewKey(cfg Config) (*Key, error) {
	k, err := ParseKey(cfg.Key)
	if err != nil {
		return nil, err
	}
	return &Key{cfg: cfg, key: k}, nil
}

// ParseKey reads a .p8 key.
func ParseKey(p8 string) (*ecdsa.PrivateKey, error) {
	block, _ := pem.Decode([]byte(p8))
	if block == nil {
		return nil, errors.New("push: not a PEM key")
	}
	k, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("push: %w", err)
	}
	ec, ok := k.(*ecdsa.PrivateKey)
	if !ok {
		return nil, errors.New("push: not an EC key")
	}
	return ec, nil
}

// Token implements Signer.
func (c *Key) Token(context.Context) (string, string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token != "" && time.Since(c.made) < 50*time.Minute {
		return c.token, c.cfg.Topic, nil
	}
	enc := base64.RawURLEncoding
	head, _ := json.Marshal(map[string]string{"alg": "ES256", "kid": c.cfg.KeyID})
	claims, _ := json.Marshal(map[string]any{"iss": c.cfg.TeamID, "iat": time.Now().Unix()})
	unsigned := enc.EncodeToString(head) + "." + enc.EncodeToString(claims)
	sum := sha256.Sum256([]byte(unsigned))
	r, s, err := ecdsa.Sign(rand.Reader, c.key, sum[:])
	if err != nil {
		return "", "", err
	}
	sig := append(pad32(r), pad32(s)...)
	c.token, c.made = unsigned+"."+enc.EncodeToString(sig), time.Now()
	return c.token, c.cfg.Topic, nil
}

func pad32(n *big.Int) []byte {
	b := n.Bytes()
	out := make([]byte, 32)
	copy(out[32-len(b):], b)
	return out
}

// Message is one push.
type Message struct {
	Token   string // device token, or the activity's push token
	Sandbox bool   // development builds use Apple's sandbox
	// Kind is "alert", "background", "voip" (an incoming call, sent to the
	// app's .voip topic and never delivered late) or "liveactivity" (starts,
	// updates or ends a Live Activity).
	Kind     string
	Priority int // 10 now, 5 when convenient
	Payload  any
	// Collapse lets a newer message replace an older one still waiting.
	Collapse string
}

// Send delivers one message.
func (c *Client) Send(ctx context.Context, by Signer, m Message) error {
	tok, topic, err := by.Token(ctx)
	if err != nil {
		return err
	}
	host := "https://api.push.apple.com"
	if m.Sandbox {
		host = "https://api.sandbox.push.apple.com"
	}
	if c.Host != "" {
		host = c.Host
	}
	body, err := json.Marshal(m.Payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, host+"/3/device/"+m.Token, bytes.NewReader(body))
	if err != nil {
		return err
	}
	switch m.Kind {
	case "voip":
		topic += ".voip"
		req.Header.Set("apns-expiration", "0")
	case "liveactivity":
		topic += ".push-type.liveactivity"
	}
	req.Header.Set("authorization", "bearer "+tok)
	req.Header.Set("apns-topic", topic)
	req.Header.Set("apns-push-type", m.Kind)
	prio := m.Priority
	if prio == 0 {
		prio = 10
	}
	req.Header.Set("apns-priority", fmt.Sprint(prio))
	if m.Collapse != "" {
		req.Header.Set("apns-collapse-id", m.Collapse)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		return nil
	}
	var reason struct {
		Reason string `json:"reason"`
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
	json.Unmarshal(raw, &reason)
	if resp.StatusCode == http.StatusGone || reason.Reason == "BadDeviceToken" || reason.Reason == "Unregistered" {
		return ErrGone
	}
	return fmt.Errorf("push: %d %s", resp.StatusCode, reason.Reason)
}
