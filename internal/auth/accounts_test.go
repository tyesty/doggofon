package auth

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/descope/virtualwebauthn"

	"github.com/tyesty/doggofon/internal/store"
)

type site struct {
	*testing.T
	a   *Auth
	db  *store.Store
	mux *http.ServeMux
}

func open(t *testing.T, cfg Config) *site {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "doggofon.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	cfg.PublicURL, cfg.Accounts = "https://dog.example", db
	a, err := New(context.Background(), cfg, store.Signins{Store: db})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	a.Routes(mux)
	mux.HandleFunc("GET /auth/login", a.Login)
	mux.HandleFunc("POST /auth/app/token", a.AppToken)
	return &site{t, a, db, mux}
}

// post returns the answer and the cookie of a new sign-in.
func (s *site) post(path, cookie string, body map[string]any) (int, map[string]any, string) {
	s.Helper()
	raw, _ := json.Marshal(body)
	r := httptest.NewRequest("POST", "https://dog.example/auth/"+path, bytes.NewReader(raw))
	if cookie != "" {
		r.AddCookie(&http.Cookie{Name: cookieName, Value: cookie})
	}
	w := httptest.NewRecorder()
	s.mux.ServeHTTP(w, r)
	out := map[string]any{}
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	for _, c := range w.Result().Cookies() {
		if c.Name == cookieName {
			if !c.Secure || !c.HttpOnly {
				s.Error("the cookie is not protected")
			}
			return w.Code, out, c.Value
		}
	}
	return w.Code, out, ""
}

func (s *site) user(cookie string) *User {
	r := httptest.NewRequest("GET", "/", nil)
	r.AddCookie(&http.Cookie{Name: cookieName, Value: cookie})
	return s.a.User(r)
}

func (s *site) refused(why, path, cookie string, body map[string]any) {
	s.Helper()
	if code, out, c := s.post(path, cookie, body); code < 400 || out["error"] != why || c != "" {
		s.Errorf("%s: want %s, got %d %v", path, why, code, out)
	}
}

const secret = "correct horse"

// first sets up the account of Anna with a password.
func (s *site) first() string {
	s.Helper()
	code, out, cookie := s.post("enroll/password", "", map[string]any{"code": s.a.SetupCode(), "name": " Anna ", "password": secret, "next": "/welcome"})
	if code != 200 || out["next"] != "/welcome" || cookie == "" {
		s.Fatalf("setup: %d %v", code, out)
	}
	return cookie
}

func (s *site) invite(name string, admin bool) string {
	s.Helper()
	link, err := s.a.Invite(name, admin)
	if err != nil {
		s.Fatal(err)
	}
	token, ok := strings.CutPrefix(link, "https://dog.example/invite#")
	if !ok {
		s.Fatal(link)
	}
	return token
}

func TestSetupNeedsTheCodeAndWorksOnce(t *testing.T) {
	s := open(t, Config{})
	code := s.a.SetupCode()
	if len(code) != 12 {
		t.Fatalf("code %q", code)
	}
	wrong := "000000000000"
	if code == wrong {
		wrong = "111111111111"
	}
	s.refused("wrong_code", "enroll/password", "", map[string]any{"code": wrong, "name": "Eve", "password": secret})
	s.refused("login_required", "enroll/password", "", map[string]any{"name": "Eve", "password": secret})
	s.refused("bad_password", "enroll/password", "", map[string]any{"code": code, "name": "Anna", "password": "short"})
	s.refused("person_required", "enroll/password", "", map[string]any{"code": code[:4] + " " + code[4:8] + " " + code[8:], "name": " ", "password": secret})
	u := s.user(s.first())
	if u == nil || u.Name != "Anna" || !u.Admin {
		t.Fatalf("%+v", u)
	}
	s.refused("wrong_code", "enroll/password", "", map[string]any{"code": code, "name": "Eve", "password": secret})
	again, err := New(context.Background(), Config{PublicURL: "https://dog.example", Accounts: s.db}, store.Signins{Store: s.db})
	if err != nil || again.SetupCode() != "" {
		t.Error("a restart opened the setup again", err)
	}
}

// Strangers must not be able to keep people out by guessing.
func TestStrangersDoNotLockAnybodyOut(t *testing.T) {
	s := open(t, Config{Key: "key"})
	for range 12 {
		s.refused("wrong_code", "enroll/password", "", map[string]any{"code": "x", "name": "Eve", "password": secret})
	}
	s.first()
	try := func(password, known string) (int, string) {
		raw, _ := json.Marshal(map[string]any{"name": "Anna", "password": password})
		r := httptest.NewRequest("POST", "https://dog.example/auth/password", bytes.NewReader(raw))
		r.AddCookie(&http.Cookie{Name: knownCookie, Value: known})
		w := httptest.NewRecorder()
		s.mux.ServeHTTP(w, r)
		for _, c := range w.Result().Cookies() {
			if c.Name == knownCookie {
				return w.Code, c.Value
			}
		}
		return w.Code, ""
	}
	code, known := try(secret, "")
	if code != 200 || known == "" {
		t.Fatal(code)
	}
	for range 12 {
		try("wrong horse", "made up")
	}
	if code, _ := try(secret, "made up"); code != 429 {
		t.Error("a stranger can go on guessing", code)
	}
	if code, _ := try(secret, known); code != 200 {
		t.Error("the owner is locked out", code)
	}
}

func TestWhatEndsWithAnAccount(t *testing.T) {
	s := open(t, Config{})
	anna := s.first()
	cut := 0
	s.a.Ended = func() { cut++ }
	accept := func(link, name string) string {
		s.Helper()
		code, _, cookie := s.post("enroll/password", "", map[string]any{"invite": link[strings.Index(link, "#")+1:], "name": name, "password": secret})
		if code != 200 {
			s.Fatal(code)
		}
		return cookie
	}
	link, err := s.a.Invite("Ben", true)
	if err != nil {
		t.Fatal(err)
	}
	ben := s.user(accept(link, "Ben"))
	if cut != 0 {
		t.Error("a new person interrupts the picture")
	}
	assistant := func(token string) {
		t.Helper()
		if err := s.db.AddToken("Assistant", token, "Ben", ben.Subject); err != nil {
			t.Fatal(err)
		}
	}
	works := func(token string) bool { ok, _ := s.db.UseToken(token); return ok }
	assistant("one")
	if link, err = s.a.Relink(ben.Account); err != nil {
		t.Fatal(err)
	}
	accept(link, "Benno") // with another name
	if works("one") || cut != 1 {
		t.Error("a link leaves the assistant or the open picture", cut)
	}
	assistant("two")
	if err := s.a.SetAdmin(s.user(anna), ben.Account, false); err != nil || works("two") {
		t.Error("the assistant outlives the rights", err)
	}
	assistant("three")
	if err := s.a.Remove(s.user(anna), ben.Account); err != nil || works("three") || cut != 2 {
		t.Error("something is left of the account", err, cut)
	}
	if s.user(anna) == nil {
		t.Error("Anna is signed out as well")
	}
}

func TestPassword(t *testing.T) {
	s := open(t, Config{})
	s.first()
	s.refused("wrong_password", "password", "", map[string]any{"name": "Anna", "password": "wrong horse"})
	s.refused("wrong_password", "password", "", map[string]any{"name": "Nobody", "password": ""})
	code, out, cookie := s.post("password", "", map[string]any{"name": "anna ", "password": secret, "next": "//evil.example"})
	if code != 200 || out["next"] != "/" || s.user(cookie) == nil {
		t.Errorf("%d %v", code, out)
	}
	for range 10 {
		s.post("password", "", map[string]any{"name": "Anna", "password": "wrong horse"})
	}
	s.refused("too_many", "password", "", map[string]any{"name": "Anna", "password": secret})
	if a, _ := s.db.AccountNamed("anna"); a == nil || strings.Contains(a.Password, secret) {
		t.Error("the password lies in the database")
	}
}

func TestInviteWorksOnce(t *testing.T) {
	s := open(t, Config{})
	anna := s.first()
	token := s.invite("Ben", false)
	s.refused("wrong_password", "password", "", map[string]any{"name": "Ben", "password": ""})
	s.refused("invite_gone", "enroll/check", "", map[string]any{"invite": token + "x"})
	s.refused("name_taken", "enroll/password", "", map[string]any{"invite": token, "name": "ANNA", "password": secret})
	if _, out, _ := s.post("enroll/check", "", map[string]any{"invite": token}); out["name"] != "Ben" {
		t.Error(out)
	}
	_, _, ben := s.post("enroll/password", "", map[string]any{"invite": token, "name": "Benno", "password": secret})
	if u := s.user(ben); u == nil || u.Admin || u.Name != "Benno" {
		t.Fatalf("%+v", u)
	}
	s.refused("invite_gone", "enroll/password", "", map[string]any{"invite": token, "name": "Eve", "password": secret})

	// Rights and removal count at once, also for whoever is signed in.
	id, by := s.user(ben).Account, s.user(anna)
	if err := s.a.SetAdmin(by, id, true); err != nil || !s.user(ben).Admin {
		t.Error("rights", err)
	}
	if err := s.a.Remove(by, id); err != nil || s.user(ben) != nil {
		t.Error("removed", err)
	}
	if s.a.Remove(by, by.Account) != ErrOwnAccount || s.a.SetAdmin(by, by.Account, false) != ErrOwnAccount || s.user(anna) == nil {
		t.Error("the last admin can go")
	}
}

func TestInviteRunsOut(t *testing.T) {
	s := open(t, Config{})
	s.first()
	token := s.invite("Ben", false)
	a, _ := s.db.AccountNamed("Ben")
	a.Until = time.Now().Add(-time.Second)
	if err := s.db.SaveAccount(*a); err != nil {
		t.Fatal(err)
	}
	s.refused("invite_gone", "enroll/password", "", map[string]any{"invite": token, "name": "Ben", "password": secret})
}

func TestNewLinkReplacesTheOldAccess(t *testing.T) {
	s := open(t, Config{})
	old := s.first()
	link, err := s.a.Relink(s.user(old).Account)
	if err != nil {
		t.Fatal(err)
	}
	if s.user(old) == nil {
		t.Error("signed out before the link was used")
	}
	_, _, fresh := s.post("enroll/password", "", map[string]any{"invite": link[strings.Index(link, "#")+1:], "name": "Anna", "password": "another horse"})
	if u := s.user(fresh); u == nil || !u.Admin || s.user(old) != nil {
		t.Errorf("%+v", u)
	}
	s.refused("wrong_password", "password", "", map[string]any{"name": "Anna", "password": secret})
}

func TestNewPasswordEndsOtherSignIns(t *testing.T) {
	s := open(t, Config{})
	here := s.first()
	_, _, there := s.post("password", "", map[string]any{"name": "Anna", "password": secret})
	if code, out, _ := s.post("enroll/password", here, map[string]any{"password": "another horse"}); code != 200 {
		t.Fatal(out)
	}
	if s.user(here) == nil || s.user(there) != nil {
		t.Error("wrong sign-in ended")
	}
}

func TestPasskey(t *testing.T) {
	s := open(t, Config{})
	party := virtualwebauthn.RelyingParty{Name: "Doggofon", ID: "dog.example", Origin: "https://dog.example"}
	device := virtualwebauthn.NewAuthenticator()
	key := virtualwebauthn.NewCredential(virtualwebauthn.KeyTypeEC2)
	make := func(p virtualwebauthn.RelyingParty, cookie string, claim map[string]any) (int, map[string]any, string) {
		code, begun, _ := s.post("enroll/begin", cookie, claim)
		if code != 200 {
			return code, begun, ""
		}
		raw, _ := json.Marshal(map[string]any{"publicKey": begun["options"]})
		options, err := virtualwebauthn.ParseAttestationOptions(string(raw))
		if err != nil {
			t.Fatal(err)
		}
		device.Options.UserHandle = []byte(options.UserID)
		return s.post("enroll/finish", cookie, map[string]any{"id": begun["id"], "credential": json.RawMessage(virtualwebauthn.CreateAttestationResponse(p, device, key, *options))})
	}
	foreign := party
	foreign.Origin = "https://evil.example"
	if code, out, _ := make(foreign, "", map[string]any{"code": s.a.SetupCode(), "name": "Anna"}); code != 401 || out["error"] != "passkey_failed" {
		t.Errorf("foreign page: %d %v", code, out)
	}
	code, out, cookie := make(party, "", map[string]any{"code": s.a.SetupCode(), "name": "Anna"})
	if code != 200 || s.user(cookie) == nil {
		t.Fatalf("%d %v", code, out)
	}
	device.AddCredential(key)

	use := func(k virtualwebauthn.Credential, target map[string]any) (int, map[string]any, string) {
		_, begun, _ := s.post("passkey/begin", "", nil)
		raw, _ := json.Marshal(map[string]any{"publicKey": begun["options"]})
		options, err := virtualwebauthn.ParseAssertionOptions(string(raw))
		if err != nil {
			t.Fatal(err)
		}
		body := map[string]any{"id": begun["id"], "credential": json.RawMessage(virtualwebauthn.CreateAssertionResponse(party, device, k, *options))}
		for k, v := range target {
			body[k] = v
		}
		code, out, cookie := s.post("passkey/finish", "", body)
		// The same answer must not work twice.
		s.refused("passkey_failed", "passkey/finish", "", body)
		return code, out, cookie
	}
	if code, out, cookie := use(key, nil); code != 200 || s.user(cookie) == nil {
		t.Errorf("%d %v", code, out)
	}
	if code, out, _ := use(virtualwebauthn.NewCredential(virtualwebauthn.KeyTypeEC2), nil); code != 401 {
		t.Errorf("unknown passkey: %d %v", code, out)
	}

	// The app gets a code instead of a cookie.
	code, out, cookie = use(key, map[string]any{"challenge": strings.Repeat("a", 43), "device": "iPhone"})
	if next, _ := out["next"].(string); code != 200 || cookie != "" || !strings.HasPrefix(next, AppReturn+"?code=") {
		t.Errorf("app: %d %v", code, out)
	}
	list, err := s.a.People(nil)
	if err != nil || len(list) != 1 || list[0].Passkeys != 1 || list[0].Password {
		t.Errorf("%+v %v", list, err)
	}
	// After a new link the lost passkey is worthless.
	link, _ := s.a.Relink(list[0].ID)
	if code, out, _ := s.post("enroll/password", "", map[string]any{"invite": link[strings.Index(link, "#")+1:], "name": "Anna", "password": secret}); code != 200 {
		t.Fatal(out)
	}
	if code, _, _ := use(key, nil); code != 401 {
		t.Error("the lost passkey still works")
	}
}

func TestAppSignIn(t *testing.T) {
	s := open(t, Config{})
	s.first()
	challenge := hashChallenge("secret of the app")
	w := httptest.NewRecorder()
	s.mux.ServeHTTP(w, httptest.NewRequest("GET", "/auth/login?app=1&device=iPhone&challenge="+challenge, nil))
	if to := w.Header().Get("Location"); to != "/signin?challenge="+challenge+"&device=iPhone" {
		t.Fatal(to)
	}
	_, out, _ := s.post("password", "", map[string]any{"name": "Anna", "password": secret, "challenge": challenge, "device": "iPhone"})
	code := strings.TrimPrefix(out["next"].(string), AppReturn+"?code=")
	if status, out, _ := s.post("app/token", "", map[string]any{"code": code, "verifier": "secret of the app"}); status != 200 || s.user(out["token"].(string)) == nil {
		t.Errorf("%d %v", status, out)
	}
}

func TestWithoutAccounts(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "doggofon.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	a, err := New(context.Background(), Config{}, store.Signins{Store: db})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	a.Routes(mux)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("POST", "/auth/password", strings.NewReader("{}")))
	if w.Code != 404 || a.SetupCode() != "" {
		t.Error(w.Code)
	}
}

func hashChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}
