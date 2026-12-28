// Package auth signs people in with an OpenID Connect provider (Pocket ID, Authentik,
// Keycloak, …) or with accounts of its own, and keeps their sessions.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/go-webauthn/webauthn/webauthn"
	"golang.org/x/oauth2"

	"github.com/tyesty/doggofon/internal/store"
)

// User is a signed-in person.
type User struct {
	Subject string `json:"subject"`
	Name    string `json:"name"`
	Email   string `json:"email"`
	Admin   bool   `json:"admin"`
	Picture string `json:"picture,omitempty"` // profile picture URL from the identity provider
	Account string `json:"account,omitempty"` // id of the account when Doggofon signed them in itself
}

// Config comes from the environment.
type Config struct {
	Issuer       string // e.g. https://id.example.com
	ClientID     string
	ClientSecret string // empty for a public client with PKCE
	PublicURL    string // where Doggofon is reached, e.g. https://doggofon.example.com
	AllowedGroup string // when set, only members may sign in
	AdminGroup   string // when set, members may change settings; otherwise everyone may
	ProviderName string // what the provider is called on the sign-in page
	// Accounts holds the people whom Doggofon signs in itself; nil without them.
	Accounts *store.Store
	// Key signs the cookie that tells a browser from which somebody signed in before from a stranger's.
	Key string
}

// Sessions stores sessions; the store package implements it.
type Sessions interface {
	CreateSession(hash string, user []byte, expires time.Time) error
	Session(hash string) ([]byte, time.Time, error)
	DeleteSession(hash string) error
}

const (
	cookieName  = "doggofon_session"
	sessionLife = 30 * 24 * time.Hour
	appLife     = 365 * 24 * time.Hour
	maxStates   = 10000
	stateLife   = 10 * time.Minute
	grantLife   = 2 * time.Minute
)

// Everybody as the allowed group lets in whoever the provider lets in.
const Everybody = "*"

// AppReturn is where the app's sign-in window ends; the app catches it, the browser never loads it.
const AppReturn = "doggofon://auth"

// Auth handles sign-in and finds the user of a request.
type Auth struct {
	// Ended is called when sign-ins of others were ended, so that open pictures can be cut off.
	Ended func()

	cfg      Config
	sessions Sessions
	provider *oidc.Provider
	oauth    oauth2.Config
	verifier *oidc.IDTokenVerifier

	mu     sync.Mutex
	states map[string]flowState
	grants map[string]appGrant

	// passkeys is nil where browsers do not allow them.
	passkeys   *webauthn.WebAuthn
	ceremonies map[string]ceremony
	limits     limits
	setupCode  string
	// enrolling makes sure that a link or the setup code is only used once.
	enrolling sync.Mutex
}

type flowState struct {
	target
	verifier string
	expires  time.Time
}

// target is where a sign-in leads: a page, or the app with the hash of its
// secret (PKCE S256) and the name of the device.
type target struct {
	Next      string `json:"next"`
	Challenge string `json:"challenge"`
	Device    string `json:"device"`
}

func (t target) valid() bool {
	return t.Challenge == "" || len(t.Challenge) == 43 && len(t.Device) <= 80
}

// appGrant is a finished sign-in waiting for its app to fetch the token.
type appGrant struct {
	user      User
	challenge string
	expires   time.Time
}

// New sets up sign-in. With no issuer nobody can sign in.
func New(ctx context.Context, cfg Config, sessions Sessions) (*Auth, error) {
	a := &Auth{cfg: cfg, sessions: sessions, states: map[string]flowState{}, grants: map[string]appGrant{}, ceremonies: map[string]ceremony{}}
	if cfg.Accounts != nil {
		if err := a.openAccounts(); err != nil {
			return nil, err
		}
	}
	if cfg.Issuer == "" {
		return a, nil
	}
	if cfg.ClientID == "" || cfg.PublicURL == "" {
		return nil, errors.New("OIDC_CLIENT_ID and DOGGOFON_URL are required with OIDC_ISSUER")
	}
	// With a public provider, anybody in the world could come in.
	if cfg.AllowedGroup == "" {
		return nil, errors.New("OIDC_ALLOWED_GROUP is required with OIDC_ISSUER: the group that may sign in, or * for everybody whom the provider lets in")
	}
	if cfg.AllowedGroup == Everybody {
		cfg.AllowedGroup = ""
		a.cfg = cfg
	}
	if cfg.AdminGroup == "" {
		log.Print("auth: everybody who may sign in is an admin; OIDC_ADMIN_GROUP limits that")
	}
	p, err := oidc.NewProvider(ctx, cfg.Issuer)
	if err != nil {
		return nil, fmt.Errorf("oidc provider: %w", err)
	}
	scopes := []string{oidc.ScopeOpenID, "profile", "email"}
	if cfg.AllowedGroup != "" || cfg.AdminGroup != "" {
		scopes = append(scopes, "groups")
	}
	a.provider = p
	a.oauth = oauth2.Config{
		ClientID:     cfg.ClientID,
		ClientSecret: cfg.ClientSecret,
		Endpoint:     p.Endpoint(),
		RedirectURL:  strings.TrimRight(cfg.PublicURL, "/") + "/auth/callback",
		Scopes:       scopes,
	}
	a.verifier = p.Verifier(&oidc.Config{ClientID: cfg.ClientID})
	return a, nil
}

// User returns the user of a request, or nil.
func (a *Auth) User(r *http.Request) *User {
	tok := sessionToken(r)
	if tok == "" {
		return nil
	}
	raw, expires, err := a.sessions.Session(hashToken(tok))
	if err != nil || raw == nil || time.Now().After(expires) {
		return nil
	}
	var u User
	if json.Unmarshal(raw, &u) != nil {
		return nil
	}
	if u.Account != "" {
		return a.current(u.Account)
	}
	if a.cfg.Accounts != nil && a.cfg.Issuer == "" {
		return nil // from a provider that is no longer used
	}
	return &u
}

// SessionHash identifies the session of a request, e.g. to tie a push device to it.
func (a *Auth) SessionHash(r *http.Request) string {
	if t := sessionToken(r); t != "" {
		return hashToken(t)
	}
	return ""
}

// sessionToken reads the app's bearer token or the browser's cookie.
func sessionToken(r *http.Request) string {
	if t, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
		return strings.TrimSpace(t)
	}
	if c, err := r.Cookie(cookieName); err == nil {
		return c.Value
	}
	return ""
}

// Login starts the sign-in at the provider. The app adds app=1, the hash of
// its secret (challenge) and its device name.
func (a *Auth) Login(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	app := q.Get("app") == "1"
	st := flowState{target: target{Next: safeNext(q.Get("next"))}}
	if app {
		st.Challenge, st.Device = q.Get("challenge"), strings.TrimSpace(q.Get("device"))
		if st.Challenge == "" || !st.valid() {
			http.Error(w, "invalid app sign-in", http.StatusBadRequest)
			return
		}
	}
	// With accounts people choose on a page how they sign in.
	if a.cfg.Accounts != nil && q.Get("provider") != "1" {
		v := url.Values{"next": {st.Next}}
		if app {
			v = url.Values{"challenge": {st.Challenge}, "device": {st.Device}}
		}
		http.Redirect(w, r, "/signin?"+v.Encode(), http.StatusFound)
		return
	}
	if a.provider == nil {
		if app {
			http.Redirect(w, r, AppReturn+"?error=unavailable", http.StatusFound)
			return
		}
		http.Error(w, "sign-in is not set up", http.StatusServiceUnavailable)
		return
	}
	state, verifier := randomToken(), oauth2.GenerateVerifier()
	st.verifier = verifier
	a.mu.Lock()
	now := time.Now()
	for k, s := range a.states {
		if now.After(s.expires) {
			delete(a.states, k)
		}
	}
	st.expires = now.Add(stateLife)
	// Anybody can begin a sign-in, so unfinished ones must not fill the memory.
	dropOldest(a.states, func(s flowState) time.Time { return s.expires })
	a.states[state] = st
	a.mu.Unlock()
	// Only the browser that began a sign-in can finish it.
	http.SetCookie(w, a.cookie(stateCookie(state), hashToken(state), "/auth/callback", stateLife))
	http.Redirect(w, r, a.oauth.AuthCodeURL(state, oauth2.S256ChallengeOption(verifier)), http.StatusFound)
}

func stateCookie(state string) string { return "doggofon_state_" + hashToken(state)[:12] }

func (a *Auth) cookie(name, value, path string, life time.Duration) *http.Cookie {
	return &http.Cookie{Name: name, Value: value, Path: path, Expires: time.Now().Add(life), MaxAge: int(life / time.Second),
		HttpOnly: true, Secure: strings.HasPrefix(a.cfg.PublicURL, "https://"), SameSite: http.SameSiteLaxMode}
}

// dropOldest makes room for one more when a map is full.
func dropOldest[V any](m map[string]V, expires func(V) time.Time) {
	if len(m) < maxStates {
		return
	}
	oldest := ""
	for k, v := range m {
		if oldest == "" || expires(v).Before(expires(m[oldest])) {
			oldest = k
		}
	}
	delete(m, oldest)
}

// Callback finishes the sign-in and sets the session cookie.
func (a *Auth) Callback(w http.ResponseWriter, r *http.Request) {
	if a.provider == nil {
		http.Error(w, "sign-in is not set up", http.StatusServiceUnavailable)
		return
	}
	q := r.URL.Query()
	a.mu.Lock()
	st, ok := a.states[q.Get("state")]
	delete(a.states, q.Get("state"))
	a.mu.Unlock()
	fail := func(code string) {
		if st.Challenge != "" {
			http.Redirect(w, r, AppReturn+"?error="+code, http.StatusFound)
			return
		}
		http.Redirect(w, r, "/?signin="+code, http.StatusFound)
	}
	mine, err := r.Cookie(stateCookie(q.Get("state")))
	if !ok || time.Now().After(st.expires) || err != nil || mine.Value != hashToken(q.Get("state")) {
		fail("expired")
		return
	}
	http.SetCookie(w, a.cookie(mine.Name, "", "/auth/callback", -time.Second))
	if e := q.Get("error"); e != "" {
		log.Printf("auth: provider error %q: %q", e, q.Get("error_description"))
		fail("provider")
		return
	}
	u, err := a.exchange(r.Context(), q.Get("code"), st.verifier)
	if err != nil {
		log.Printf("auth: %v", err)
		code := "failed"
		if errors.Is(err, errNotAllowed) {
			code = "denied"
		}
		fail(code)
		return
	}
	next, err := a.finish(w, *u, st.target)
	if err != nil {
		log.Printf("auth: %v", err)
		fail("failed")
		return
	}
	http.Redirect(w, r, next, http.StatusFound)
}

// finish signs somebody in and returns where to go: the browser gets its
// cookie, the app a code for its token.
func (a *Auth) finish(w http.ResponseWriter, u User, t target) (string, error) {
	if u.Account != "" {
		http.SetCookie(w, a.cookie(knownCookie, a.known(u.Account), "/auth", appLife))
	}
	if t.Challenge != "" {
		code := randomToken()
		a.mu.Lock()
		for k, g := range a.grants {
			if time.Now().After(g.expires) {
				delete(a.grants, k)
			}
		}
		a.grants[code] = appGrant{user: u, challenge: t.Challenge, expires: time.Now().Add(grantLife)}
		a.mu.Unlock()
		log.Printf("auth: %q signed in on the app (%q)", u.Name, t.Device)
		return AppReturn + "?code=" + url.QueryEscape(code), nil
	}
	token := randomToken()
	raw, _ := json.Marshal(u)
	expires := time.Now().Add(sessionLife)
	if err := a.sessions.CreateSession(hashToken(token), raw, expires); err != nil {
		return "", err
	}
	http.SetCookie(w, a.cookie(cookieName, token, "/", sessionLife))
	log.Printf("auth: %q signed in (admin=%v)", u.Name, u.Admin)
	return safeNext(t.Next), nil
}

// AppToken hands the app its token for the sign-in it just finished: the code
// from the sign-in window plus the secret whose hash it sent at the start.
func (a *Auth) AppToken(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Code     string `json:"code"`
		Verifier string `json:"verifier"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<10)).Decode(&b) != nil {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	a.mu.Lock()
	g, ok := a.grants[b.Code]
	delete(a.grants, b.Code)
	a.mu.Unlock()
	sum := sha256.Sum256([]byte(b.Verifier))
	if !ok || time.Now().After(g.expires) ||
		subtle.ConstantTimeCompare([]byte(base64.RawURLEncoding.EncodeToString(sum[:])), []byte(g.challenge)) != 1 {
		http.Error(w, "sign-in expired", http.StatusUnauthorized)
		return
	}
	token := randomToken()
	raw, _ := json.Marshal(g.user)
	if err := a.sessions.CreateSession(hashToken(token), raw, time.Now().Add(appLife)); err != nil {
		log.Printf("auth: %v", err)
		http.Error(w, "could not sign in", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"token": token, "user": g.user})
}

// Logout ends the session of the browser or the app.
func (a *Auth) Logout(w http.ResponseWriter, r *http.Request) {
	if t := sessionToken(r); t != "" {
		_ = a.sessions.DeleteSession(hashToken(t))
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "", Path: "/", MaxAge: -1, HttpOnly: true})
	w.WriteHeader(http.StatusNoContent)
}

var errNotAllowed = errors.New("not in the allowed group")

func (a *Auth) exchange(ctx context.Context, code, verifier string) (*User, error) {
	tok, err := a.oauth.Exchange(ctx, code, oauth2.VerifierOption(verifier))
	if err != nil {
		return nil, fmt.Errorf("token exchange: %w", err)
	}
	rawID, ok := tok.Extra("id_token").(string)
	if !ok {
		return nil, errors.New("no id_token in the token response")
	}
	idt, err := a.verifier.Verify(ctx, rawID)
	if err != nil {
		return nil, fmt.Errorf("verify id_token: %w", err)
	}
	var cl struct {
		Name     string `json:"name"`
		Username string `json:"preferred_username"`
		Email    string `json:"email"`
		Picture  string `json:"picture"`
		Groups   any    `json:"groups"`
	}
	if err := idt.Claims(&cl); err != nil {
		return nil, err
	}
	groups := claimList(cl.Groups)
	if a.cfg.AllowedGroup != "" && !slices.Contains(groups, a.cfg.AllowedGroup) {
		return nil, fmt.Errorf("%s: %w", cl.Email, errNotAllowed)
	}
	name := cl.Name
	if name == "" {
		name = cl.Username
	}
	return &User{
		Subject: idt.Subject,
		Name:    name,
		Email:   cl.Email,
		Picture: cl.Picture,
		Admin:   a.cfg.AdminGroup == "" || slices.Contains(groups, a.cfg.AdminGroup),
	}, nil
}

// claimList reads groups sent as an array or as one string.
func claimList(v any) []string {
	switch t := v.(type) {
	case []any:
		var out []string
		for _, x := range t {
			if s, ok := x.(string); ok {
				out = append(out, s)
			}
		}
		return out
	case string:
		return strings.Fields(strings.ReplaceAll(t, ",", " "))
	}
	return nil
}

// safeNext keeps redirects on this site.
func safeNext(next string) string {
	u, err := url.Parse(next)
	if next == "" || err != nil || u.IsAbs() || u.Host != "" || !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") ||
		strings.Contains(next, "\\") || len(next) > 512 { // browsers read \ as /
		return "/"
	}
	return next
}

func randomToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func hashToken(t string) string {
	h := sha256.Sum256([]byte(t))
	return hex.EncodeToString(h[:])
}
