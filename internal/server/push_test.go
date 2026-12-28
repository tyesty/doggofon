package server

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tyesty/doggofon/internal/push"
	"github.com/tyesty/doggofon/internal/store"
)

func TestPushSetup(t *testing.T) {
	secret := "dgf_" + strings.Repeat("b", 43)
	var admin []string
	joined, blocked, unusual := 0, false, false
	relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/join":
			raw, _ := io.ReadAll(r.Body)
			switch {
			case strings.Contains(string(raw), "late"):
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			case !strings.Contains(string(raw), `"challenge":"c","key":"k","statement":"genuine"`):
				w.WriteHeader(http.StatusUnprocessableEntity)
				return
			}
			joined++
			fmt.Fprintf(w, `{"key":"%s@%s"}`, secret, r.Host)
		case r.URL.Path == "/token" && blocked:
			w.WriteHeader(http.StatusForbidden)
		case r.URL.Path == "/token" && r.Header.Get("Authorization") == "Bearer "+secret:
			io.WriteString(w, `{"token":"signed","topic":"app","age":0}`)
		case (strings.HasPrefix(r.URL.Path, "/servers") || r.URL.Path == "/joining") && r.Header.Get("Authorization") == "Bearer boss":
			raw, _ := io.ReadAll(r.Body)
			admin = append(admin, r.Method+" "+r.URL.EscapedPath()+" "+string(raw))
			if r.Method == http.MethodDelete || r.Method == http.MethodPut && r.URL.Path == "/joining" {
				w.WriteHeader(http.StatusNoContent)
			} else if r.URL.Path == "/joining" {
				fmt.Fprintf(w, `{"open":true,"today":12,"unusual":%t}`, unusual)
			} else {
				io.WriteString(w, `[]`)
			}
		default:
			w.WriteHeader(http.StatusUnauthorized)
		}
	}))
	defer relay.Close()
	var sent []string
	apple := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { sent = append(sent, r.URL.Path) }))
	defer apple.Close()

	s, db := hosted(t)
	s.opt.Relay = push.NewRelay()
	s.opt.Notifier = NewNotifier(s.opt.Relay, db)
	s.opt.Notifier.client.Host = apple.URL
	for name, user := range map[string]string{"admin": `{"subject":"1","admin":true}`, "phone": `{"subject":"1"}`, "other": `{"subject":"2"}`} {
		if err := (store.Signins{Store: db}).CreateSession(hash(name), []byte(user), time.Now().Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	call := func(method, path, body string) (int, string) {
		r := httptest.NewRequest(method, "https://doggofon.example"+path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer admin")
		w := httptest.NewRecorder()
		s.Guarded().ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	want := func(method, path, body string, code int, part string) {
		t.Helper()
		if got, out := call(method, path, body); got != code || !strings.Contains(out, part) {
			t.Fatalf("%s %s: %d %s", method, path, got, out)
		}
	}
	host := strings.TrimPrefix(relay.URL, "http://")
	want("GET", "/api/push", "", 200, `"set":false`)
	want("GET", "/api/setup", "", 200, `"pushMissing":true`)
	want("POST", "/api/push/join", `{"relay":"a/b","challenge":"c","key":"k","statement":"genuine"}`, 502, "bad_request")
	want("POST", "/api/push/join", `{"relay":"`+host+`","challenge":"c","key":"k","statement":"made up"}`, 502, "push_proof")
	want("GET", "/api/push", "", 200, `"problem":"push_proof"`)
	want("POST", "/api/push/join", `{"relay":"`+host+`","challenge":"late","key":"k","statement":"genuine"}`, 502, "push_busy")
	want("POST", "/api/push/join", `{"relay":"`+host+`","code":"the-code-of-an-old-app"}`, 502, "bad_request")
	want("GET", "/api/setup", "", 200, `"pushMissing":true`)
	for range 2 { // a second device changes nothing
		want("POST", "/api/push/join", `{"relay":"`+host+`","challenge":"c","key":"k","statement":"genuine"}`, 204, "")
	}
	if kept, _ := db.Setting(SettingRelay); joined != 1 || kept != secret+"@"+host {
		t.Fatal(joined)
	}
	want("GET", "/api/setup", "", 200, `"pushMissing":false`)
	if _, out := call("GET", "/api/push", ""); !strings.Contains(out, `"set":true`) || strings.Contains(out, secret) {
		t.Fatal(out)
	}
	want("POST", "/api/push/test", "", 409, "push_no_device")

	// Only the devices of whoever asks get the test.
	for token, owner := range map[string]string{"aa": "phone", "bb": "other"} {
		if err := db.SetDevice(store.Device{Token: token, Lang: "de"}, hash(owner)); err != nil {
			t.Fatal(err)
		}
	}
	want("POST", "/api/push/test", "", 200, `"sent":1`)
	if len(sent) != 1 || sent[0] != "/3/device/aa" {
		t.Fatal(sent)
	}
	want("GET", "/api/push", "", 200, `"sent":"20`)

	// A blocked server stays blocked, also when the app comes by again.
	blocked = true
	if err := s.opt.Relay.SetAccess(secret + "@" + host); err != nil {
		t.Fatal(err)
	}
	want("POST", "/api/push/test", "", 502, "push_refused")
	want("POST", "/api/push/join", `{"relay":"`+host+`","challenge":"c","key":"k","statement":"genuine"}`, 204, "")
	if joined != 1 {
		t.Fatal("joined again")
	}

	// The servers of a relay are only managed where its secret is.
	want("GET", "/api/servers", "", 404, "")
	s.opt.RelayURL, s.opt.RelaySecret = relay.URL, "boss"
	want("GET", "/api/servers", "", 200, "[]")
	want("PUT", "/api/servers/3", `{"blocked":true}`, 200, "")
	want("DELETE", "/api/servers/3", "", 204, "")
	if got := strings.Join(admin, "|"); got != `GET /servers |PUT /servers/3 {"blocked":true}|DELETE /servers/3 ` {
		t.Fatal(got)
	}
	want("GET", "/api/servers/joining", "", 200, `"open":true`)
	want("PUT", "/api/servers/joining", `{}`, 400, "bad_request")
	want("PUT", "/api/servers/joining", `{"open":false}`, 204, "")
	if got := admin[len(admin)-1]; got != `PUT /joining {"open":false}` {
		t.Fatal(got)
	}

	// Many new servers are worth a notification, but only to admins.
	blocked, sent = false, nil
	if err := s.opt.Relay.SetAccess(secret + "@" + host); err != nil {
		t.Fatal(err)
	}
	if err := db.SetDevice(store.Device{Token: "cc", Lang: "de"}, hash("admin")); err != nil {
		t.Fatal(err)
	}
	if s.checkJoining(t.Context()) || sent != nil {
		t.Fatal("told about nothing")
	}
	unusual = true
	if !s.checkJoining(t.Context()) || len(sent) != 1 || sent[0] != "/3/device/cc" {
		t.Fatal(sent)
	}
	s.opt.RelaySecret = "wrong"
	want("GET", "/api/servers", "", 502, "relay_unreachable")
}
