package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestICE(t *testing.T) {
	asked, broken := 0, false
	relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		if r.URL.Path != "/v1/turn/keys/key/credentials/generate-ice-servers" || r.Header.Get("Authorization") != "Bearer secret" {
			t.Errorf("wrong request: %s", r.URL.Path)
		}
		if broken {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusCreated)
		w.Write([]byte(`{"iceServers":[{"urls":["turn:relay:3478"],"username":"u","credential":"c"}]}`))
	}))
	defer relay.Close()

	if got := (&ICE{}).Servers(context.Background()); got == nil || len(got) != 0 {
		t.Errorf("nothing set up: %s", got)
	}
	i := &ICE{STUN: []string{"stun:a"}, TurnKey: "key", TurnToken: "secret", base: relay.URL}
	for range 2 {
		got := i.Servers(context.Background())
		if len(got) != 2 || string(got[0]) != `{"urls":["stun:a"]}` || !strings.Contains(string(got[1]), "turn:relay") {
			t.Errorf("servers: %s", got)
		}
	}
	if asked != 1 {
		t.Errorf("asked %d times instead of once", asked)
	}
	broken = true
	i = &ICE{STUN: []string{"stun:a"}, TurnKey: "key", TurnToken: "secret", base: relay.URL}
	if got := i.Servers(context.Background()); len(got) != 1 {
		t.Errorf("a broken relay must leave the direct way: %s", got)
	}
}

func TestOwnTurn(t *testing.T) {
	url := []string{"turn:relay:3478"}
	for name, c := range map[string]struct {
		turn Turn
		ok   bool
	}{
		"nothing":           {Turn{}, true},
		"fixed login":       {Turn{URLs: url, User: "u", Password: "p"}, true},
		"secret":            {Turn{URLs: url, Secret: "s"}, true},
		"no login":          {Turn{URLs: url}, false},
		"half a login":      {Turn{URLs: url, User: "u"}, false},
		"login, no address": {Turn{Secret: "s"}, false},
		"not a TURN server": {Turn{URLs: []string{"https://relay"}, Secret: "s"}, false},
		"slashes":           {Turn{URLs: []string{"turn://relay"}, Secret: "s"}, false},
	} {
		if err := c.turn.Check(); (err == nil) != c.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
	got := (&ICE{Turn: Turn{URLs: url, User: "u", Password: "p"}}).Servers(context.Background())
	if len(got) != 1 || string(got[0]) != `{"credential":"p","urls":["turn:relay:3478"],"username":"u"}` {
		t.Errorf("fixed login: %s", got)
	}
	// Checked with: printf 1000086400:doggofon | openssl dgst -sha1 -hmac s -binary | base64
	if got := string(Turn{URLs: url, Secret: "s"}.server(time.Unix(1000000000, 0))); got != `{"credential":"u6Btk5yVzNIxFr6hsgZ3pnFlwN0=","urls":["turn:relay:3478"],"username":"1000086400:doggofon"}` {
		t.Errorf("login from the secret: %s", got)
	}
}
