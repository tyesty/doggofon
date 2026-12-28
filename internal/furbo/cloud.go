package furbo

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// cloud is Furbo's service on the internet. Doggofon only signs in there and asks for the key of the
// camera; picture and sound never go through it.
type cloud struct {
	keys Keys
	base string
	http *http.Client
}

const (
	cloudURL = "https://product.furbo.co"
	appAgent = "Furbo/7.65.0 (Linux; Android 14)"
)

// Keys belong to the maker of the camera and are the same for everybody. They are not part of
// Doggofon; whoever runs it with a Furbo brings them.
type Keys struct {
	Login    string // the Authorization header with which the Furbo app introduces itself
	Password string // the public key with which the app encrypts passwords, base64
	Library  string // the license key with which the app opens the library
}

func (k Keys) complete() bool { return k.Login != "" && k.Password != "" && k.Library != "" }

// apiError is a refusal; it never holds what Furbo answered, because that may contain keys.
type apiError struct {
	Path         string
	Status, Code int
}

func (e *apiError) Error() string {
	return fmt.Sprintf("furbo %s: status %d, code %d", e.Path, e.Status, e.Code)
}

const (
	codeSignIn      = 12002 // wrong password, or a sign-in that has ended
	codeNeedsMail   = 12101
	codeWrong       = 12102
	codeExpired     = 12103
	codeTooMany     = 80001
	codeRateLimited = 80002
)

func isCode(err error, codes ...int) bool {
	var e *apiError
	if errors.As(err, &e) {
		for _, c := range codes {
			if e.Code == c {
				return true
			}
		}
	}
	return false
}

// encrypt hides a password the way the app does; only Furbo can read the result.
func (k Keys) encrypt(password string) (string, error) {
	der, err := base64.StdEncoding.DecodeString(k.Password)
	if err != nil {
		return "", err
	}
	key, err := x509.ParsePKIXPublicKey(der)
	if err != nil {
		return "", err
	}
	out, err := rsa.EncryptPKCS1v15(rand.Reader, key.(*rsa.PublicKey), []byte(password))
	return base64.StdEncoding.EncodeToString(out), err
}

// post sends a request and fills out. A refusal fills it, too: it carries the next step of a sign-in.
func (c *cloud) post(ctx context.Context, path string, in, out any) error {
	body, err := json.Marshal(in)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", c.keys.Login)
	req.Header.Set("User-Agent", appAgent)
	resp, err := c.http.Do(req)
	if err != nil {
		var u *url.Error
		if errors.As(err, &u) {
			err = u.Err // the address may contain the account
		}
		return fmt.Errorf("furbo cannot be reached: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		var e struct{ Code int }
		_ = json.Unmarshal(raw, &e)
		_ = json.Unmarshal(raw, out)
		return &apiError{strings.SplitN(path, "?", 2)[0], resp.StatusCode, e.Code}
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return errors.New("furbo sent an answer that Doggofon does not understand")
	}
	return nil
}

// signin is what Furbo gives after signing in. Proof spares the mail code the next time.
type signin struct {
	Account string `json:"AccountId"`
	Token   string `json:"CognitoToken"`
	Proof   string `json:"MfaAuthCode"`
	// Candidate is set when Furbo wants a code first.
	Candidate string `json:"MfaAuthCodeCandidate"`
}

func (s signin) complete() error {
	if s.Account == "" || s.Token == "" {
		return errors.New("furbo sent an incomplete sign-in")
	}
	return nil
}

// login signs in. candidate is not empty when a code from a mail is needed first.
func (c *cloud) login(ctx context.Context, email, password, client, proof string) (s signin, candidate string, err error) {
	in := map[string]string{"Email": email, "EncPassword": password, "MobileId": client}
	if proof != "" {
		in["MfaAuthCode"] = proof
	}
	err = c.post(ctx, "/v5/account/read/login", in, &s)
	if isCode(err, codeNeedsMail) && s.Candidate != "" {
		return signin{}, s.Candidate, nil
	}
	if err == nil {
		err = s.complete()
	}
	return s, "", err
}

// sendCode has Furbo send the mail.
func (c *cloud) sendCode(ctx context.Context, candidate string) (string, error) {
	var out signin
	if err := c.post(ctx, "/v4/account/mfa/login/send-code", map[string]string{"MfaAuthCodeCandidate": candidate, "Model": "Android"}, &out); err != nil {
		return "", err
	}
	if out.Candidate != "" {
		candidate = out.Candidate
	}
	return candidate, nil
}

// verify turns the code from the mail into a proof.
func (c *cloud) verify(ctx context.Context, candidate, code string) (string, error) {
	var out signin
	err := c.post(ctx, "/v4/account/mfa/verify", map[string]string{"MfaAuthCodeCandidate": candidate, "Code": code}, &out)
	if err == nil && out.Proof == "" {
		err = errors.New("furbo sent no proof")
	}
	return out.Proof, err
}

// device is a camera as Furbo knows it.
type device struct {
	ID          string `json:"Id"`
	Model       string `json:"ProductId"`
	UID         string `json:"P2PUuid"`
	Access      string `json:"P2PAccessToken"`
	DeviceToken string
}

func (c *cloud) devices(ctx context.Context, account, token string) ([]device, error) {
	var out struct{ DeviceList []device }
	err := c.post(ctx, "/v2/account/"+url.PathEscape(account)+"/device", map[string]string{"CognitoToken": token}, &out)
	return out.DeviceList, err
}
