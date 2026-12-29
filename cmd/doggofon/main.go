// Command doggofon watches a dog that is home alone.
package main

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/tyesty/doggofon/internal/auth"
	"github.com/tyesty/doggofon/internal/camera"
	"github.com/tyesty/doggofon/internal/furbo"
	"github.com/tyesty/doggofon/internal/media"
	"github.com/tyesty/doggofon/internal/push"
	"github.com/tyesty/doggofon/internal/server"
	"github.com/tyesty/doggofon/internal/sound"
	"github.com/tyesty/doggofon/internal/store"
	"github.com/tyesty/doggofon/internal/text"
	"github.com/tyesty/doggofon/internal/vision"
	"github.com/tyesty/doggofon/internal/watch"
)

const (
	localPort = 8470
	doorPort  = 8557 // where TCP connections for the live picture arrive on a server
	lanPort   = 8471
)

// version is set when the image is built.
var version = "dev"

// appVersion is the newest release of the apps, set when the image is built.
var appVersion string

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "doggofon:", err)
		os.Exit(1)
	}
}

func env(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}

// writable creates the folder if necessary and tries it, before something gets lost later.
func writable(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".try-")
	if err != nil {
		return err
	}
	return errors.Join(f.Close(), os.Remove(f.Name()))
}

func run() error {
	if len(os.Args) > 1 {
		return command(os.Args[1:])
	}
	if os.Getenv("DOGGOFON_DEBUG") != "" {
		slog.SetLogLoggerLevel(slog.LevelDebug)
	}
	data, err := filepath.Abs(env("DOGGOFON_DATA", "data"))
	if err != nil {
		return err
	}
	for _, dir := range []string{data, filepath.Join(data, "clips")} {
		if err := writable(dir); err != nil {
			return fmt.Errorf("cannot write to %s, its folder has to belong to user %d: %w", dir, os.Getuid(), err)
		}
	}
	ffmpeg, err := exec.LookPath(env("DOGGOFON_FFMPEG", "ffmpeg"))
	if err != nil {
		return errors.New("ffmpeg is missing")
	}
	go2rtc, err := filepath.Abs(env("DOGGOFON_GO2RTC", ".tools/go2rtc"))
	if err != nil {
		return err
	}
	if _, err := os.Stat(go2rtc); err != nil {
		return errors.New("go2rtc is missing, run scripts/fetch-tools.sh first")
	}
	classes, err := sound.New(env("DOGGOFON_ONNXRUNTIME", ".tools/libonnxruntime.dylib"), env("DOGGOFON_MODEL", "models/yamnet.onnx"))
	if err != nil {
		return err
	}
	defer classes.Close()
	eyes, err := vision.New(env("DOGGOFON_ONNXRUNTIME", ".tools/libonnxruntime.dylib"), env("DOGGOFON_VISION", "models/yolox_tiny.onnx"))
	if err != nil {
		return err
	}
	defer eyes.Close()
	db, err := store.Open(filepath.Join(data, "doggofon.db"))
	if err != nil {
		return err
	}
	defer db.Close()
	name, err := db.Setting(server.SettingDog)
	if err != nil {
		return err
	}
	text.SetDog(name)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	opt := server.Options{Version: version, AppVersion: appVersion, FFmpeg: ffmpeg, VoiceDir: filepath.Join(data, "voices"), PublicURL: strings.TrimRight(os.Getenv("DOGGOFON_URL"), "/")}
	opt.ICE = &server.ICE{STUN: strings.Fields(os.Getenv("DOGGOFON_STUN")), TurnKey: os.Getenv("DOGGOFON_TURN_KEY"), TurnToken: os.Getenv("DOGGOFON_TURN_TOKEN"),
		Turn: server.Turn{URLs: strings.Fields(os.Getenv("DOGGOFON_TURN_URL")), User: os.Getenv("DOGGOFON_TURN_USER"), Password: os.Getenv("DOGGOFON_TURN_PASSWORD"), Secret: os.Getenv("DOGGOFON_TURN_SECRET")}}
	if err := opt.ICE.Turn.Check(); err != nil {
		return err
	}
	webrtc := "127.0.0.1:8555"
	lan := os.Getenv("DOGGOFON_LAN") == "1"
	// With a public address Doggofon is a server behind a proxy, otherwise it serves this machine.
	hosted := opt.PublicURL != ""
	if !hosted && (os.Getenv("DOGGOFON_SERVER") == "1" || os.Getenv("OIDC_ISSUER") != "") {
		return errors.New("set DOGGOFON_URL to the address of Doggofon, for example https://doggofon.example.com")
	}
	if hosted {
		lan, webrtc = false, ":8555"
		if opt.Key, err = server.LoadKey(data); err != nil {
			return err
		}
		// Own accounts are the default. Next to a sign-in provider somebody has to want them.
		var accounts *store.Store
		if env("DOGGOFON_ACCOUNTS", "1") == "1" && os.Getenv("OIDC_ISSUER") == "" || os.Getenv("DOGGOFON_ACCOUNTS") == "1" {
			accounts = db
		}
		opt.AppURL = os.Getenv("DOGGOFON_APP_URL")
		opt.Auth, err = auth.New(ctx, auth.Config{
			Accounts: accounts, ProviderName: os.Getenv("OIDC_NAME"),
			Issuer: os.Getenv("OIDC_ISSUER"), ClientID: os.Getenv("OIDC_CLIENT_ID"), ClientSecret: os.Getenv("OIDC_CLIENT_SECRET"),
			PublicURL: opt.PublicURL, AllowedGroup: os.Getenv("OIDC_ALLOWED_GROUP"), AdminGroup: os.Getenv("OIDC_ADMIN_GROUP"), Key: opt.Key,
		}, store.Signins{Store: db})
		if err != nil {
			return err
		}
	}
	var cert tls.Certificate
	if lan {
		webrtc, opt.LANPort = ":8555", lanPort
		if opt.Key, err = server.LoadKey(data); err != nil {
			return err
		}
		if cert, err = server.Certificate(data); err != nil {
			return err
		}
	}
	films := camera.File{}
	if dir := os.Getenv("DOGGOFON_TESTDATA"); dir != "" {
		if films.Dir, err = filepath.Abs(dir); err != nil {
			return err
		}
	}

	// Furbo needs the maker's library and keys, which are not part of Doggofon. The library only exists for Linux.
	var link []string
	if program, library := os.Getenv("DOGGOFON_FURBO_LINK"), os.Getenv("DOGGOFON_FURBO_LIBRARY"); program != "" && library != "" {
		if _, err := os.Stat(library); err == nil {
			link = []string{program, library}
		}
	}
	furbos := furbo.New(link, furbo.Keys{Login: os.Getenv("DOGGOFON_FURBO_LOGIN"), Password: os.Getenv("DOGGOFON_FURBO_KEY"), Library: os.Getenv("DOGGOFON_FURBO_LICENSE")})
	furbos.Save = func(id string, c camera.Config) error { return db.SetCameraConfig(id, c) }

	// The kinds of cameras, in the order in which they are offered. A new one only has to be added here.
	opt.Cameras = camera.NewRegistry(camera.Phone{}, camera.NewC230(), camera.NewONVIF(), furbos, camera.RTSP{}, films)

	// A second Doggofon would record into the same database and fight over the cameras.
	address := fmt.Sprintf("127.0.0.1:%d", localPort)
	if hosted {
		address = fmt.Sprintf(":%d", localPort)
	}
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return fmt.Errorf("Doggofon is already running, or port %d is taken", localPort)
	}

	m, err := media.New(media.Options{Binary: go2rtc, FFmpeg: ffmpeg, Dir: data, APIPort: 1985, RTSPPort: 8556, WebRTCListen: webrtc,
		Candidates: strings.Fields(os.Getenv("DOGGOFON_WEBRTC_CANDIDATES")), STUN: opt.ICE.STUN, Cameras: opt.Cameras})
	if err != nil {
		return err
	}
	if hosted {
		// The way for networks without UDP is open to the internet, so it does not lead to go2rtc directly.
		l, err := net.Listen("tcp", fmt.Sprintf(":%d", doorPort))
		if err != nil {
			return err
		}
		go media.NewDoor(8555).Serve(ctx, l)
	}
	mediaDone := make(chan struct{})
	go func() { defer close(mediaDone); m.Run(ctx, db.Cameras) }()
	ready, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := m.Ready(ready); err != nil {
		stop()
		<-mediaDone
		return fmt.Errorf("go2rtc did not start: %w", err)
	}
	hub := watch.NewHub(ctx, db, classes, ffmpeg, data, m.StreamURL)
	hub.Eyes, hub.Kinds = eyes, opt.Cameras
	days, err := strconv.Atoi(env("DOGGOFON_KEEP_DAYS", "30"))
	if err != nil || days < 0 {
		return errors.New("DOGGOFON_KEEP_DAYS must be a number of days, 0 keeps clips forever")
	}
	hub.KeepClips = time.Duration(days) * 24 * time.Hour
	var signer push.Signer
	if raw := os.Getenv("APNS_KEY"); raw != "" {
		pem, err := base64.StdEncoding.DecodeString(raw)
		if err != nil {
			return errors.New("APNS_KEY must be the base64 of the .p8 file")
		}
		if signer, err = push.NewKey(push.Config{Key: string(pem), KeyID: os.Getenv("APNS_KEY_ID"), TeamID: os.Getenv("APNS_TEAM_ID"), Topic: env("APNS_TOPIC", "dev.tyesty.kaz")}); err != nil {
			return err
		}
	} else {
		opt.Relay = push.NewRelay()
		opt.Relay.Name = text.Dog
		access, err := db.Setting(server.SettingRelay)
		if err != nil {
			return err
		}
		if err := opt.Relay.SetAccess(access); err != nil {
			slog.Error("notifications", "err", err)
		}
		go opt.Relay.Run(ctx)
		signer = opt.Relay
	}
	opt.Notifier = server.NewNotifier(signer, db)
	opt.RelayURL, opt.RelaySecret = strings.TrimRight(os.Getenv("DOGGOFON_RELAY_URL"), "/"), os.Getenv("DOGGOFON_RELAY_SECRET")
	srv := server.New(opt, hub, db, m)
	opt.Notifier.Skip, opt.Notifier.Picture = srv.IsFilming, hub.Picture
	if opt.Auth != nil {
		opt.Auth.Ended = m.Reload // go2rtc starts anew, which ends all open pictures
	}
	hub.Notify, hub.Follow = opt.Notifier.Notify, opt.Notifier.Follow
	go opt.Notifier.Run(ctx)
	go srv.GuardRelay(ctx)
	if err := hub.Start(); err != nil {
		return err
	}
	failed := make(chan error, 2)
	handler := srv.Local()
	if hosted {
		handler = srv.Guarded()
	}
	local := &http.Server{Handler: handler, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute, MaxHeaderBytes: 32 << 10}
	go func() { failed <- local.Serve(listener) }()
	if opt.Auth != nil {
		if code := opt.Auth.SetupCode(); code != "" {
			fmt.Printf("Nobody can sign in yet. Open %s and enter this setup code: %s %s\n", opt.PublicURL, code[:4], code[4:8]+" "+code[8:])
		}
	}
	fmt.Println("Doggofon: " + env("DOGGOFON_URL", fmt.Sprintf("http://localhost:%d", localPort)))
	home := &http.Server{Addr: fmt.Sprintf(":%d", lanPort), Handler: srv.Guarded(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute, MaxHeaderBytes: 32 << 10,
		TLSConfig: &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}}
	if lan {
		go func() { failed <- home.ListenAndServeTLS("", "") }()
		fmt.Println("Home network: on, open Cameras in Doggofon to connect a phone")
	}

	select {
	case <-ctx.Done():
		err = nil
	case err = <-failed:
	}
	stop()
	end, done := context.WithTimeout(context.Background(), 2*time.Second)
	defer done()
	_ = local.Shutdown(end)
	_ = home.Shutdown(end)
	hub.Wait()
	<-mediaDone
	return err
}

// command runs a job on the server instead of Doggofon itself.
func command(args []string) error {
	if len(args) == 1 && args[0] == "busy" {
		return busy()
	}
	if len(args) == 1 && args[0] == "signout" {
		return signOut()
	}
	if args[0] != "access" || len(args) > 2 {
		return errors.New("usage: doggofon access [name] prints a link with which somebody can sign in again, doggofon signout signs everybody out, doggofon busy succeeds during a recording")
	}
	base := os.Getenv("DOGGOFON_URL")
	if base == "" {
		return errors.New("DOGGOFON_URL is not set")
	}
	db, err := store.Open(filepath.Join(env("DOGGOFON_DATA", "data"), "doggofon.db"))
	if err != nil {
		return err
	}
	defer db.Close()
	list, err := db.Accounts()
	if err != nil {
		return err
	}
	for _, a := range list {
		if len(args) == 2 && !strings.EqualFold(a.Name, args[1]) || len(args) == 1 && !a.Admin {
			continue
		}
		link, err := auth.NewLink(db, a, base)
		if err != nil {
			return err
		}
		fmt.Printf("Link for %s, works once within 7 days:\n%s\n", a.Name, link)
		return nil
	}
	return errors.New("there is no such account")
}

// signOut ends all sign-ins, for example after somebody lost access at the sign-in provider.
func signOut() error {
	db, err := store.Open(filepath.Join(env("DOGGOFON_DATA", "data"), "doggofon.db"))
	if err != nil {
		return err
	}
	defer db.Close()
	if err := db.EndEverything(); err != nil {
		return err
	}
	fmt.Println("Everybody is signed out, and all assistants are removed.")
	return nil
}

// busy lets scripts wait with an update until nothing is recorded.
func busy() error {
	db, err := store.Open(filepath.Join(env("DOGGOFON_DATA", "data"), "doggofon.db"))
	if err != nil {
		return err
	}
	defer db.Close()
	if _, err := db.Running(); errors.Is(err, store.ErrNotFound) {
		return errors.New("nothing is recorded")
	} else if err != nil {
		return err
	}
	fmt.Println("recording")
	return nil
}
