package auth

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestTheProviderIsNamedOnlyWhenThereIsOne(t *testing.T) {
	for want, c := range map[string]Config{"": {ProviderName: "Pocket ID"}, "Pocket ID": {Issuer: "https://id.example.com", ProviderName: "Pocket ID"}, "OpenID Connect": {Issuer: "https://id.example.com"}} {
		if got := (&Auth{cfg: c}).Provider(); got != want {
			t.Errorf("%q instead of %q", got, want)
		}
	}
}

func TestProviderNeedsAGroup(t *testing.T) {
	var p *httptest.Server
	p = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"issuer":%q,"authorization_endpoint":"%s/a","token_endpoint":"%s/t","jwks_uri":"%s/k"}`, p.URL, p.URL, p.URL, p.URL)
	}))
	defer p.Close()
	cfg := Config{Issuer: p.URL, ClientID: "dog", PublicURL: "https://dog.example"}
	if _, err := New(t.Context(), cfg, nil); err == nil {
		t.Fatal("everybody in the world may come in")
	}
	cfg.AllowedGroup = Everybody
	a, err := New(t.Context(), cfg, nil)
	if err != nil {
		t.Fatal(err)
	}

	// Only the browser that began can finish.
	begin := func() (string, []*http.Cookie) {
		w := httptest.NewRecorder()
		a.Login(w, httptest.NewRequest("GET", "/auth/login", nil))
		to, _ := url.Parse(w.Header().Get("Location"))
		return to.Query().Get("state"), w.Result().Cookies()
	}
	finish := func(state string, cookies []*http.Cookie) string {
		r := httptest.NewRequest("GET", "/auth/callback?error=x&state="+state, nil)
		for _, c := range cookies {
			r.AddCookie(c)
		}
		w := httptest.NewRecorder()
		a.Callback(w, r)
		return w.Header().Get("Location")
	}
	one, first := begin()
	two, second := begin()
	if got := finish(one, second); got != "/?signin=expired" {
		t.Error(got)
	}
	if got := finish(two, append(first, second...)); got != "/?signin=provider" {
		t.Error(got)
	}

	// Many strangers do not cancel a sign-in that is under way, except for the oldest.
	mine, cookies := begin()
	for range maxStates - 1 {
		begin()
	}
	if len(a.states) != maxStates || finish(mine, cookies) != "/?signin=provider" {
		t.Error("the sign-in is gone")
	}
}

func TestSafeNext(t *testing.T) {
	for next, want := range map[string]string{"/history?x=1": "/history?x=1", "": "/", "//evil.example": "/", "/\\evil.example": "/", "/\t/evil.example": "/", "https://evil.example": "/", "/" + strings.Repeat("a", 600): "/"} {
		if got := safeNext(next); got != want {
			t.Errorf("%q leads to %q", next, got)
		}
	}
}
