package server

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const cookieName = "doggofon_camera"

// LoadKey returns the secret the camera keys are made from, creating it on first use.
func LoadKey(dir string) (string, error) {
	path := filepath.Join(dir, "access.key")
	if b, err := os.ReadFile(path); err == nil && len(strings.TrimSpace(string(b))) >= 32 {
		return strings.TrimSpace(string(b)), nil
	}
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	key := hex.EncodeToString(b)
	return key, os.WriteFile(path, []byte(key), 0o600)
}

// Addresses lists the private IPv4 addresses of this machine.
func Addresses() []net.IP {
	var list []net.IP
	ifaces, _ := net.Interfaces()
	for _, i := range ifaces {
		if i.Flags&net.FlagUp == 0 || i.Flags&(net.FlagLoopback|net.FlagPointToPoint) != 0 {
			continue
		}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && n.IP.IsPrivate() {
				list = append(list, n.IP.To4())
			}
		}
	}
	return list
}

// Certificate loads or creates a self-signed certificate. Browsers only hand out the camera
// over HTTPS; a phone has to accept this certificate once.
func Certificate(dir string) (tls.Certificate, error) {
	certFile, keyFile := filepath.Join(dir, "lan.crt"), filepath.Join(dir, "lan.pem")
	if c, err := tls.LoadX509KeyPair(certFile, keyFile); err == nil {
		if leaf, err := x509.ParseCertificate(c.Certificate[0]); err == nil && time.Until(leaf.NotAfter) > 7*24*time.Hour && covers(leaf) {
			return c, nil
		}
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	if err != nil {
		return tls.Certificate{}, err
	}
	t := &x509.Certificate{
		SerialNumber: serial, Subject: pkix.Name{CommonName: "Doggofon"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().AddDate(1, 0, 0),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses: Addresses(), DNSNames: []string{"localhost"}, BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, t, t, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, err
	}
	pk, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return tls.Certificate{}, err
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pk})
	if err := os.WriteFile(certFile, certPEM, 0o600); err != nil {
		return tls.Certificate{}, err
	}
	if err := os.WriteFile(keyFile, keyPEM, 0o600); err != nil {
		return tls.Certificate{}, err
	}
	return tls.X509KeyPair(certPEM, keyPEM)
}

func covers(leaf *x509.Certificate) bool {
	for _, ip := range Addresses() {
		if leaf.VerifyHostname(ip.String()) != nil {
			return false
		}
	}
	return true
}

// localOnly guards the listener without a key: it must be addressed as this machine, so that a
// foreign web page cannot reach it under its own name.
func localOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil {
			host = r.Host
		}
		if host != "localhost" && host != "127.0.0.1" {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// guard lets signed-in people use everything and a filming phone only send its own camera and
// play what is meant for it.
// The interface itself holds no data.
func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		open := !strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/api/camera-login"
		if !open && !s.signedIn(r) && !s.mayPublish(r) {
			fail(w, http.StatusUnauthorized, "login_required")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) signedIn(r *http.Request) bool {
	return s.opt.Auth != nil && s.opt.Auth.User(r) != nil
}

// stillIn tells whether somebody who holds a connection open may keep it. Without sign-in only
// this machine gets here.
func (s *Server) stillIn(r *http.Request) bool {
	return s.opt.Auth == nil || s.signedIn(r) || s.mayPublish(r)
}

func (s *Server) mayPublish(r *http.Request) bool {
	id, ok := strings.CutPrefix(r.URL.Path, "/api/cameras/")
	if !ok {
		return false
	}
	id, rest, _ := strings.Cut(id, "/")
	switch voice, play := strings.CutPrefix(rest, "voices/"); {
	case r.Method == http.MethodPost && rest == "publish", r.Method == http.MethodGet && rest == "ice":
	case r.Method == http.MethodGet && rest == "calls", r.Method == http.MethodPut && rest == "battery":
	case r.Method == http.MethodGet && play && voice != "" && !strings.Contains(voice, "/"):
	default:
		return false
	}
	c, err := r.Cookie(cookieName)
	return err == nil && s.cameraKeyMatches(id, c.Value)
}

// cameraKey is the secret in the QR code of one camera. Removing the camera makes it worthless.
func (s *Server) cameraKey(id string) string {
	m := hmac.New(sha256.New, []byte(s.opt.Key))
	m.Write([]byte("film:" + id))
	return hex.EncodeToString(m.Sum(nil))
}

func (s *Server) cameraKeyMatches(id, key string) bool {
	return s.opt.Key != "" && hmac.Equal([]byte(key), []byte(s.cameraKey(id)))
}

// cameraLogin turns the key from the QR code into a cookie.
func (s *Server) cameraLogin(w http.ResponseWriter, r *http.Request) {
	var in struct{ Camera, Key string }
	if !decode(w, r, &in) {
		return
	}
	if !s.cameraKeyMatches(in.Camera, in.Key) {
		fail(w, http.StatusUnauthorized, "wrong_key")
		return
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: in.Key, Path: "/api/cameras/" + in.Camera, MaxAge: 180 * 24 * 3600, HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode})
	w.WriteHeader(http.StatusNoContent)
}

// cameraLink returns the address for the QR code; empty when no phone can reach Doggofon.
func (s *Server) cameraLink(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	base := s.opt.PublicURL
	if base == "" && s.opt.LANPort != 0 {
		if ips := Addresses(); len(ips) > 0 {
			base = fmt.Sprintf("https://%s:%d", ips[0], s.opt.LANPort)
		}
	}
	out := map[string]string{"url": ""}
	if base != "" {
		out["url"] = fmt.Sprintf("%s/join#%s/%s", base, id, s.cameraKey(id))
	}
	reply(w, out)
}
