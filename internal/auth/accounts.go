package auth

import (
	"cmp"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"log"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"golang.org/x/time/rate"

	"github.com/tyesty/doggofon/internal/store"
)

const (
	inviteLife   = 7 * 24 * time.Hour
	ceremonyLife = 5 * time.Minute
	nameMax      = 40
)

// Problem is an error that the interface translates.
type Problem string

func (p Problem) Error() string { return string(p) }

// What can go wrong with accounts.
const (
	ErrTooMany       = Problem("too_many")
	ErrWrongCode     = Problem("wrong_code")
	ErrInviteGone    = Problem("invite_gone")
	ErrWrongPassword = Problem("wrong_password")
	ErrPasskey       = Problem("passkey_failed")
	ErrPassword      = Problem("bad_password")
	ErrName          = Problem("person_required")
	ErrNameTaken     = Problem("name_taken")
	ErrSignIn        = Problem("login_required")
	ErrOwnAccount    = Problem("own_account")
	errBody          = Problem("bad_request")
)

// limits slows down guessing. Names share buckets, so that guessing at many
// names does not fill the memory.
type limits struct {
	mu      sync.Mutex
	buckets [512]*rate.Limiter
}

func (l *limits) allow(key string) bool {
	h := fnv.New32a()
	_, _ = h.Write([]byte(key))
	l.mu.Lock()
	defer l.mu.Unlock()
	b := &l.buckets[h.Sum32()%uint32(len(l.buckets))]
	if *b == nil {
		*b = rate.NewLimiter(rate.Every(30*time.Second), 10)
	}
	return (*b).Allow()
}

// knownCookie stays in a browser from which somebody signed in to an account.
const knownCookie = "doggofon_known"

func (a *Auth) known(account string) string {
	m := hmac.New(sha256.New, []byte(a.cfg.Key))
	m.Write([]byte("known:" + account))
	return hex.EncodeToString(m.Sum(nil))
}

// knows tells whether somebody signed in to this account from this browser before. They have tries
// of their own, so that strangers who guess at a name cannot keep its owner out.
func (a *Auth) knows(r *http.Request, account string) bool {
	c, err := r.Cookie(knownCookie)
	return err == nil && a.cfg.Key != "" && hmac.Equal([]byte(c.Value), []byte(a.known(account)))
}

// ceremony is a passkey that the browser is just making or using.
type ceremony struct {
	session webauthn.SessionData
	// enroll is nil for a sign-in.
	enroll  *enrollment
	expires time.Time
}

// enrollment is somebody who is getting a way to sign in.
type enrollment struct {
	account store.Account
	// invite is the hash of the link, setup marks the first account. Without
	// both a signed-in person adds something to their own account.
	invite string
	setup  bool
}

// person is an account in the eyes of the passkey library.
type person struct {
	*store.Account
	keys []webauthn.Credential
}

func (p person) WebAuthnID() []byte                         { return []byte(p.ID) }
func (p person) WebAuthnName() string                       { return p.Name }
func (p person) WebAuthnDisplayName() string                { return p.Name }
func (p person) WebAuthnCredentials() []webauthn.Credential { return p.keys }

func toPerson(a *store.Account) (person, error) {
	p := person{Account: a}
	if len(a.Passkeys) > 0 {
		if err := json.Unmarshal(a.Passkeys, &p.keys); err != nil {
			return p, fmt.Errorf("passkeys of %s: %w", a.Name, err)
		}
	}
	return p, nil
}

func (a *Auth) openAccounts() error {
	u, err := url.Parse(a.cfg.PublicURL)
	if err != nil || u.Hostname() == "" {
		return errors.New("DOGGOFON_URL must be the address of Doggofon, for example https://doggofon.example.com")
	}
	// Browsers only offer passkeys over HTTPS and on this machine.
	if u.Scheme == "https" || u.Hostname() == "localhost" {
		a.passkeys, err = webauthn.New(&webauthn.Config{
			RPID: u.Hostname(), RPDisplayName: "Doggofon", RPOrigins: []string{u.Scheme + "://" + u.Host},
			AuthenticatorSelection: protocol.AuthenticatorSelection{
				ResidentKey: protocol.ResidentKeyRequirementRequired, RequireResidentKey: protocol.ResidentKeyRequired(),
				UserVerification: protocol.VerificationRequired,
			},
			// Some password managers add results that nobody asked for. None are used here.
			ExtensionsUnsolicitedOutputPolicy: protocol.UnsolicitedOutputPolicyIgnore,
		})
		if err != nil {
			return err
		}
	}
	list, err := a.cfg.Accounts.Accounts()
	if err != nil {
		return err
	}
	if len(list) == 0 && a.cfg.Issuer == "" {
		// Long enough to need no limit, with which strangers could keep the owner out.
		n, err := rand.Int(rand.Reader, big.NewInt(1e12))
		if err != nil {
			return err
		}
		a.setupCode = fmt.Sprintf("%012d", n)
	}
	return nil
}

// SetupCode is what the first person has to enter, "" once there is somebody.
func (a *Auth) SetupCode() string {
	a.enrolling.Lock()
	defer a.enrolling.Unlock()
	return a.setupCode
}

// HasAccounts tells whether Doggofon signs people in itself.
func (a *Auth) HasAccounts() bool { return a.cfg.Accounts != nil }

// Provider is what the sign-in provider is called, "" without one.
func (a *Auth) Provider() string {
	if a.cfg.Issuer == "" {
		return ""
	}
	return cmp.Or(a.cfg.ProviderName, "OpenID Connect")
}

// current returns an account as it is now, so that a change of rights or a
// removal counts at once.
func (a *Auth) current(id string) *User {
	if a.cfg.Accounts == nil {
		return nil
	}
	acc, err := a.cfg.Accounts.Account(id)
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			log.Printf("auth: %v", err)
		}
		return nil
	}
	u := toUser(acc)
	return &u
}

func toUser(a *store.Account) User {
	return User{Subject: a.ID, Name: a.Name, Admin: a.Admin, Account: a.ID}
}

// Methods tells the sign-in page what it can offer.
func (a *Auth) Methods(w http.ResponseWriter, r *http.Request) {
	answer(w, map[string]any{"accounts": a.HasAccounts(), "passkeys": a.passkeys != nil, "setup": a.SetupCode() != "",
		"provider": a.cfg.Issuer != "", "providerName": a.cfg.ProviderName})
}

// Routes adds everything for accounts.
func (a *Auth) Routes(mux *http.ServeMux) {
	if !a.HasAccounts() {
		return
	}
	for path, f := range map[string]func(http.ResponseWriter, *http.Request) (any, error){
		"/auth/password": a.passwordLogin, "/auth/passkey/begin": a.passkeyBegin, "/auth/passkey/finish": a.passkeyFinish,
		"/auth/enroll/check": a.enrollCheck, "/auth/enroll/password": a.enrollPassword,
		"/auth/enroll/begin": a.enrollBegin, "/auth/enroll/finish": a.enrollFinish,
	} {
		mux.HandleFunc("POST "+path, func(w http.ResponseWriter, r *http.Request) {
			out, err := f(w, r)
			if err != nil {
				refuse(w, err)
				return
			}
			answer(w, out)
		})
	}
}

func answer(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(v)
}

func refuse(w http.ResponseWriter, err error) {
	var p Problem
	status := http.StatusBadRequest
	switch {
	case !errors.As(err, &p):
		log.Printf("auth: %v", err)
		p, status = "internal", http.StatusInternalServerError
	case p == ErrTooMany:
		status = http.StatusTooManyRequests
	case p == ErrWrongPassword || p == ErrPasskey || p == ErrSignIn:
		status = http.StatusUnauthorized
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": string(p)})
}

func read(w http.ResponseWriter, r *http.Request, v any) error {
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(v) != nil {
		return errBody
	}
	return nil
}

// done signs in and tells the page where to go.
func (a *Auth) done(w http.ResponseWriter, acc *store.Account, t target) (any, error) {
	if !t.valid() {
		return nil, errBody
	}
	next, err := a.finish(w, toUser(acc), t)
	return map[string]string{"next": next}, err
}

func (a *Auth) passwordLogin(w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Name, Password string
		target
	}
	if err := read(w, r, &in); err != nil {
		return nil, err
	}
	if len(in.Password) > 4*passwordMax {
		return nil, ErrWrongPassword
	}
	acc, err := a.cfg.Accounts.AccountNamed(in.Name)
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			return nil, err
		}
		acc = &store.Account{}
	}
	bucket := "name:" + strings.ToLower(strings.TrimSpace(in.Name))
	if acc.ID != "" && a.knows(r, acc.ID) {
		bucket = "known:" + acc.ID
	}
	if !a.limits.allow(bucket) {
		return nil, ErrTooMany
	}
	if !checkPassword(acc.Password, in.Password) {
		return nil, ErrWrongPassword
	}
	return a.done(w, acc, in.target)
}

// begin remembers a ceremony and returns what the browser needs for it.
func (a *Auth) begin(options any, session *webauthn.SessionData, e *enrollment) any {
	id, now := randomToken(), time.Now()
	a.mu.Lock()
	defer a.mu.Unlock()
	for k, c := range a.ceremonies {
		if now.After(c.expires) {
			delete(a.ceremonies, k)
		}
	}
	dropOldest(a.ceremonies, func(c ceremony) time.Time { return c.expires })
	a.ceremonies[id] = ceremony{*session, e, now.Add(ceremonyLife)}
	return map[string]any{"id": id, "options": options}
}

// take returns a ceremony once.
func (a *Auth) take(id string, enroll bool) (*ceremony, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	c, ok := a.ceremonies[id]
	delete(a.ceremonies, id)
	if !ok || time.Now().After(c.expires) || (c.enroll != nil) != enroll {
		return nil, ErrPasskey
	}
	return &c, nil
}

func (a *Auth) passkeyBegin(http.ResponseWriter, *http.Request) (any, error) {
	if a.passkeys == nil {
		return nil, ErrPasskey
	}
	options, session, err := a.passkeys.BeginDiscoverableLogin(webauthn.WithUserVerification(protocol.VerificationRequired))
	if err != nil {
		return nil, err
	}
	return a.begin(options.Response, session, nil), nil
}

type passkeyAnswer struct {
	ID         string          `json:"id"`
	Credential json.RawMessage `json:"credential"`
	target
}

func (a *Auth) passkeyFinish(w http.ResponseWriter, r *http.Request) (any, error) {
	var in passkeyAnswer
	if err := read(w, r, &in); err != nil {
		return nil, err
	}
	c, err := a.take(in.ID, false)
	if err != nil {
		return nil, err
	}
	parsed, err := protocol.ParseCredentialRequestResponseBytes(in.Credential)
	if err != nil {
		return nil, badPasskey(err)
	}
	// Two sign-ins at once must not overwrite each other's counters, nor a new key.
	a.enrolling.Lock()
	defer a.enrolling.Unlock()
	user, key, err := a.passkeys.ValidatePasskeyLogin(func(_, handle []byte) (webauthn.User, error) {
		acc, err := a.cfg.Accounts.Account(string(handle))
		if err != nil {
			return nil, err
		}
		return toPerson(acc)
	}, c.session, parsed)
	if err != nil {
		return nil, badPasskey(err)
	}
	p := user.(person)
	for i := range p.keys {
		if string(p.keys[i].ID) == string(key.ID) {
			p.keys[i] = *key
		}
	}
	if p.Passkeys, err = json.Marshal(p.keys); err != nil {
		return nil, err
	}
	if err := a.cfg.Accounts.SaveAccount(*p.Account); err != nil {
		return nil, err
	}
	return a.done(w, p.Account, in.target)
}

func badPasskey(err error) error {
	var e *protocol.Error
	if errors.As(err, &e) {
		log.Printf("auth: passkey refused: %s (%s)", e.Details, e.DevInfo)
	} else {
		log.Printf("auth: passkey refused: %v", err)
	}
	return ErrPasskey
}

// claim is what entitles somebody to a way to sign in: the code of the setup,
// a link, or being signed in already.
type claim struct {
	Code   string `json:"code"`
	Invite string `json:"invite"`
	Name   string `json:"name"`
}

func (a *Auth) enrollment(r *http.Request, c claim) (*enrollment, error) {
	switch {
	case c.Code != "":
		digits := strings.Join(strings.Fields(c.Code), "")
		if want := a.SetupCode(); want == "" || subtle.ConstantTimeCompare([]byte(digits), []byte(want)) != 1 {
			return nil, ErrWrongCode
		}
		name, err := a.freeName(c.Name, "")
		return &enrollment{setup: true, account: store.Account{ID: store.NewID("p"), Name: name, Admin: true, Created: time.Now()}}, err
	case c.Invite != "":
		hash := hashToken(c.Invite)
		acc, err := a.cfg.Accounts.AccountInvited(hash)
		if errors.Is(err, store.ErrNotFound) {
			return nil, ErrInviteGone
		}
		if err != nil {
			return nil, err
		}
		if acc.Name, err = a.freeName(c.Name, acc.ID); err != nil {
			return nil, err
		}
		return &enrollment{invite: hash, account: *acc}, nil
	}
	u := a.User(r)
	if u == nil || u.Account == "" {
		return nil, ErrSignIn
	}
	if !a.limits.allow("own:" + u.Account) { // every change can interrupt all pictures for a moment
		return nil, ErrTooMany
	}
	acc, err := a.cfg.Accounts.Account(u.Account)
	if err != nil {
		return nil, err
	}
	return &enrollment{account: *acc}, nil
}

func (a *Auth) freeName(name, id string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > nameMax || strings.ContainsFunc(name, unicode.IsControl) {
		return "", ErrName
	}
	other, err := a.cfg.Accounts.AccountNamed(name)
	if err == nil && other.ID != id {
		return "", ErrNameTaken
	}
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return "", err
	}
	return name, nil
}

// enroll stores a new way to sign in. A link replaces everything from before
// and signs out everywhere, because it is also what helps after a loss.
func (a *Auth) enroll(e *enrollment, password string, key *webauthn.Credential, keep string) (*store.Account, error) {
	a.enrolling.Lock()
	defer a.enrolling.Unlock()
	acc := e.account
	switch {
	case e.setup:
		if a.setupCode == "" {
			return nil, ErrWrongCode
		}
	case e.invite != "":
		now, err := a.cfg.Accounts.AccountInvited(e.invite)
		if errors.Is(err, store.ErrNotFound) {
			return nil, ErrInviteGone
		}
		if err != nil {
			return nil, err
		}
		acc.Admin, acc.Password, acc.Passkeys = now.Admin, "", nil
	default:
		now, err := a.cfg.Accounts.Account(acc.ID)
		if errors.Is(err, store.ErrNotFound) {
			return nil, ErrSignIn
		}
		if err != nil {
			return nil, err
		}
		acc = *now
	}
	if password != "" {
		acc.Password = hashPassword(password)
	}
	if key != nil {
		p, err := toPerson(&acc)
		if err != nil {
			return nil, err
		}
		if acc.Passkeys, err = json.Marshal(append(p.keys, *key)); err != nil {
			return nil, err
		}
	}
	if e.setup || e.invite != "" {
		acc.Invite, acc.Until = "", time.Time{}
	}
	if err := a.cfg.Accounts.SaveAccount(acc); err != nil {
		if errors.Is(err, store.ErrNameTaken) {
			return nil, ErrNameTaken
		}
		return nil, err
	}
	a.setupCode = ""
	// Somebody who knew the old password must not stay signed in.
	if e.invite != "" || password != "" {
		if err := a.end(acc.ID, keep); err != nil {
			return nil, err
		}
	}
	if e.invite != "" {
		if err := a.cfg.Accounts.EndTokens(acc.ID); err != nil {
			return nil, err
		}
	}
	log.Printf("auth: %q has a new way to sign in", acc.Name)
	return &acc, nil
}

// end signs an account out everywhere except for one sign-in, also from what is open right now.
func (a *Auth) end(id, keep string) error {
	n, err := a.cfg.Accounts.EndSignins(id, keep)
	if n > 0 && a.Ended != nil {
		a.Ended()
	}
	return err
}

// enrolled ends an enrollment. Who was signed in already stays where they are.
func (a *Auth) enrolled(w http.ResponseWriter, r *http.Request, e *enrollment, password string, key *webauthn.Credential, t target) (any, error) {
	if !t.valid() {
		return nil, errBody
	}
	own, keep := !e.setup && e.invite == "", ""
	if own {
		keep = a.SessionHash(r)
	}
	acc, err := a.enroll(e, password, key, keep)
	if err != nil {
		return nil, err
	}
	if own {
		return map[string]string{"next": ""}, nil
	}
	return a.done(w, acc, t)
}

// enrollCheck tells the page behind a link whom it is for.
func (a *Auth) enrollCheck(w http.ResponseWriter, r *http.Request) (any, error) {
	var in claim
	if err := read(w, r, &in); err != nil {
		return nil, err
	}
	acc, err := a.cfg.Accounts.AccountInvited(hashToken(in.Invite))
	if errors.Is(err, store.ErrNotFound) {
		return nil, ErrInviteGone
	}
	if err != nil {
		return nil, err
	}
	return map[string]string{"name": acc.Name}, nil
}

func (a *Auth) enrollPassword(w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		claim
		Password string `json:"password"`
		target
	}
	if err := read(w, r, &in); err != nil {
		return nil, err
	}
	if n := utf8.RuneCountInString(in.Password); n < passwordMin || n > passwordMax {
		return nil, ErrPassword
	}
	e, err := a.enrollment(r, in.claim)
	if err != nil {
		return nil, err
	}
	return a.enrolled(w, r, e, in.Password, nil, in.target)
}

func (a *Auth) enrollBegin(w http.ResponseWriter, r *http.Request) (any, error) {
	var in claim
	if err := read(w, r, &in); err != nil {
		return nil, err
	}
	if a.passkeys == nil {
		return nil, ErrPasskey
	}
	e, err := a.enrollment(r, in)
	if err != nil {
		return nil, err
	}
	p, err := toPerson(&e.account)
	if err != nil {
		return nil, err
	}
	var known []protocol.CredentialDescriptor
	if e.invite == "" {
		for _, k := range p.keys {
			known = append(known, k.Descriptor())
		}
	}
	options, session, err := a.passkeys.BeginRegistration(p, webauthn.WithExclusions(known))
	if err != nil {
		return nil, err
	}
	return a.begin(options.Response, session, e), nil
}

func (a *Auth) enrollFinish(w http.ResponseWriter, r *http.Request) (any, error) {
	var in passkeyAnswer
	if err := read(w, r, &in); err != nil {
		return nil, err
	}
	c, err := a.take(in.ID, true)
	if err != nil {
		return nil, err
	}
	// Whoever adds a passkey to their own account must still be signed in to it.
	if c.enroll.invite == "" && !c.enroll.setup {
		if u := a.User(r); u == nil || u.Account != c.enroll.account.ID {
			return nil, ErrSignIn
		}
	}
	parsed, err := protocol.ParseCredentialCreationResponseBytes(in.Credential)
	if err != nil {
		return nil, badPasskey(err)
	}
	p, err := toPerson(&c.enroll.account)
	if err != nil {
		return nil, err
	}
	key, err := a.passkeys.CreateCredential(p, c.session, parsed)
	if err != nil {
		return nil, badPasskey(err)
	}
	return a.enrolled(w, r, c.enroll, "", key, in.target)
}

// Person is an account as the administration page shows it.
type Person struct {
	ID       string     `json:"id"`
	Name     string     `json:"name"`
	Admin    bool       `json:"admin"`
	Passkeys int        `json:"passkeys"`
	Password bool       `json:"password"`
	Invited  *time.Time `json:"invited"`
	Self     bool       `json:"self"`
}

// People lists all accounts.
func (a *Auth) People(by *User) ([]Person, error) {
	list, err := a.cfg.Accounts.Accounts()
	if err != nil {
		return nil, err
	}
	out := []Person{}
	for _, acc := range list {
		p, err := toPerson(&acc)
		if err != nil {
			return nil, err
		}
		j := Person{ID: acc.ID, Name: acc.Name, Admin: acc.Admin, Passkeys: len(p.keys), Password: acc.Password != "", Self: by != nil && by.Account == acc.ID}
		if acc.Invite != "" && time.Now().Before(acc.Until) {
			j.Invited = &acc.Until
		}
		out = append(out, j)
	}
	return out, nil
}

// Invite creates an account that waits for its owner and returns the link.
func (a *Auth) Invite(name string, admin bool) (string, error) {
	a.enrolling.Lock()
	defer a.enrolling.Unlock()
	name, err := a.freeName(name, "")
	if err != nil {
		return "", err
	}
	return NewLink(a.cfg.Accounts, store.Account{ID: store.NewID("p"), Name: name, Admin: admin, Created: time.Now()}, a.cfg.PublicURL)
}

// Relink makes a new link for an account. The old ways to sign in work until it is used.
func (a *Auth) Relink(id string) (string, error) {
	a.enrolling.Lock()
	defer a.enrolling.Unlock()
	acc, err := a.cfg.Accounts.Account(id)
	if err != nil {
		return "", err
	}
	return NewLink(a.cfg.Accounts, *acc, a.cfg.PublicURL)
}

// NewLink stores a link that works once. What follows # never reaches a server log.
func NewLink(db *store.Store, acc store.Account, publicURL string) (string, error) {
	token := randomToken()
	acc.Invite, acc.Until = hashToken(token), time.Now().Add(inviteLife)
	return strings.TrimRight(publicURL, "/") + "/invite#" + token, db.SaveAccount(acc)
}

// SetAdmin changes what somebody may do. Nobody changes their own account
// this way, so there is always an admin left.
func (a *Auth) SetAdmin(by *User, id string, admin bool) error {
	if by != nil && by.Account == id {
		return ErrOwnAccount
	}
	a.enrolling.Lock()
	defer a.enrolling.Unlock()
	acc, err := a.cfg.Accounts.Account(id)
	if err != nil {
		return err
	}
	acc.Admin = admin
	if err := a.cfg.Accounts.SaveAccount(*acc); err != nil || admin {
		return err
	}
	return a.cfg.Accounts.EndTokens(id) // only admins have assistants
}

// Remove deletes an account and signs it out everywhere.
func (a *Auth) Remove(by *User, id string) error {
	if by != nil && by.Account == id {
		return ErrOwnAccount
	}
	a.enrolling.Lock()
	defer a.enrolling.Unlock()
	if err := a.end(id, ""); err != nil {
		return err
	}
	return a.cfg.Accounts.DeleteAccount(id)
}
