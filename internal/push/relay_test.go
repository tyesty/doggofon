package push

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRelay(t *testing.T) {
	secret := "dgf_" + strings.Repeat("a", 43)
	asked, status, age := 0, http.StatusOK, 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		if r.URL.Path != "/token" || r.Header.Get("Authorization") != "Bearer "+secret {
			status = http.StatusUnauthorized
		}
		w.WriteHeader(status)
		fmt.Fprintf(w, `{"token":"t%d","topic":"app","age":%d}`, asked, age)
	}))
	defer srv.Close()
	ctx := context.Background()
	r := NewRelay()
	if _, _, err := r.Token(ctx); !errors.Is(err, ErrOff) {
		t.Fatal(err)
	}
	key := secret + "@" + strings.TrimPrefix(srv.URL, "http://")
	for _, bad := range []string{"x", secret, secret + "@", secret + "@a/b", secret + "@user:pw@host", secret + "@host?x", " " + key, secret + "@host/../x"} {
		if err := r.SetAccess(bad); !errors.Is(err, ErrAccess) {
			t.Errorf("%q was taken", bad)
		}
	}
	if err := r.SetAccess(key); err != nil {
		t.Fatal(err)
	}
	want := func(token string, problem error) {
		t.Helper()
		got, topic, err := r.Token(ctx)
		if got != token || (token != "" && topic != "app") || (token == "") != (err != nil) || !errors.Is(r.Problem(), problem) {
			t.Fatalf("got %q %q %v, problem %v", got, topic, err, r.Problem())
		}
	}
	age = 1200
	want("t1", nil)
	want("t1", nil)
	r.made = r.made.Add(-10 * time.Minute) // now 30 minutes old
	want("t1", nil)
	r.made = r.made.Add(-2 * time.Minute)
	want("t2", nil)

	// During an outage the token that is left is used, and the relay is not asked every time.
	status = http.StatusBadGateway
	r.made = time.Now().Add(-40 * time.Minute)
	want("t2", ErrUnreachable)
	before := asked
	want("t2", ErrUnreachable)
	if asked != before {
		t.Fatal("asked again at once")
	}
	r.made = time.Now().Add(-56 * time.Minute)
	want("", ErrUnreachable)
	status = http.StatusOK
	want(fmt.Sprintf("t%d", asked+1), nil)

	// A refused key stops everything at once.
	status = http.StatusForbidden
	r.made = time.Now().Add(-40 * time.Minute)
	want("", ErrRefused)
	if r.Missing() {
		t.Fatal("a blocked server must not introduce itself again")
	}
	status = http.StatusUnauthorized
	want("", ErrUnknown)
	if !r.Missing() {
		t.Fatal("a forgotten server has to introduce itself again")
	}
}

func TestJoin(t *testing.T) {
	var at, name, answer string
	var got Proof
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Name string
			Proof
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		at, name, got = r.URL.Path+r.Header.Get("Authorization"), in.Name, in.Proof
		fmt.Fprintf(w, `{"key":%q}`, answer)
	}))
	defer srv.Close()
	r, relay, with := NewRelay(), strings.TrimPrefix(srv.URL, "http://"), Proof{Challenge: "c", Key: "k", Statement: "s"}
	r.Name = func() string { return "Bello" }
	answer = "dgf_" + strings.Repeat("a", 43) + "@" + relay
	if key, err := r.Join(context.Background(), relay, with); err != nil || key != answer || at != "/join" || got != with || name != "Bello" {
		t.Fatal(key, err, at, name)
	}
	// A key for somewhere else is not taken.
	answer = "dgf_" + strings.Repeat("a", 43) + "@elsewhere.example"
	if _, err := r.Join(context.Background(), relay, with); !errors.Is(err, ErrUnreachable) {
		t.Fatal(err)
	}
	at = ""
	for _, bad := range []struct {
		at    string
		proof Proof
	}{{"a/b", with}, {"user@host", with}, {"", with}, {relay, Proof{}}, {relay, Proof{Challenge: "c", Key: "k"}}} {
		if _, err := r.Join(context.Background(), bad.at, bad.proof); !errors.Is(err, ErrAccess) || at != "" {
			t.Errorf("%v was taken", bad)
		}
	}
}

func TestSend(t *testing.T) {
	var got *http.Request
	var body map[string]any
	status, reason := http.StatusOK, ""
	apple := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, body = r, nil
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.WriteHeader(status)
		fmt.Fprintf(w, `{"reason":%q}`, reason)
	}))
	defer apple.Close()
	c := New()
	c.Host = apple.URL
	r := &Relay{access: "x", token: "signed", topic: "app", made: time.Now()}
	if err := c.Send(context.Background(), r, Message{Token: "ab", Kind: "liveactivity", Collapse: "c", Payload: map[string]any{"a": 1}}); err != nil {
		t.Fatal(err)
	}
	for k, v := range map[string]string{"authorization": "bearer signed", "apns-topic": "app.push-type.liveactivity", "apns-push-type": "liveactivity", "apns-priority": "10", "apns-collapse-id": "c"} {
		if got.Header.Get(k) != v {
			t.Errorf("%s: %q", k, got.Header.Get(k))
		}
	}
	if got.URL.Path != "/3/device/ab" || body["a"] != float64(1) {
		t.Error(got.URL.Path, body)
	}
	status, reason = http.StatusBadRequest, "BadDeviceToken"
	if err := c.Send(context.Background(), r, Message{Token: "ab"}); !errors.Is(err, ErrGone) {
		t.Error(err)
	}
}
