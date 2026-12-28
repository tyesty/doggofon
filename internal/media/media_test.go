package media

import (
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tyesty/doggofon/internal/camera"
	"github.com/tyesty/doggofon/internal/store"
)

func TestConfigIsPrivateAndLocal(t *testing.T) {
	m, err := New(Options{Dir: t.TempDir(), FFmpeg: "/x/ffmpeg", APIPort: 1, RTSPPort: 2, WebRTCListen: ":3", Cameras: camera.NewRegistry(camera.Phone{}, camera.RTSP{})})
	path, err := m.writeConfig([]store.Camera{
		{ID: "a", Kind: "rtsp", Config: camera.Config{"url": "rtsp://u:p@cam/s"}},
		{ID: "b", Kind: "rtsp", Config: camera.Config{"url": "exec:evil"}},
		{ID: "c", Kind: "browser"},
		{ID: "d", Kind: "unknown"},
	})
	if err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(path)
	if info.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", info.Mode())
	}
	raw, _ := os.ReadFile(path)
	s := string(raw)
	if strings.Contains(s, "evil") || !strings.Contains(s, `"c": []`) || strings.Contains(s, `"d"`) || !strings.Contains(s, "127.0.0.1:1") {
		t.Error(s)
	}
}

// own is a camera whose driver fetches the picture itself.
type own struct{ camera.Phone }

func (own) Info() camera.Info                           { return camera.Info{Kind: "own"} }
func (own) Source(camera.Config) (camera.Source, error) { return camera.Source{Own: true}, nil }
func (own) Stream(_ context.Context, c camera.Camera, w io.Writer) error {
	_, err := io.WriteString(w, "picture of "+c.ID+" with "+c.Config["key"])
	return err
}

func TestDriverStreamsItself(t *testing.T) {
	m, err := New(Options{Dir: t.TempDir(), FFmpeg: "/x/ffmpeg", Cameras: camera.NewRegistry(camera.Phone{}, own{})})
	if err != nil {
		t.Fatal(err)
	}
	cam := store.Camera{ID: "a", Kind: "own", Config: camera.Config{"key": "k"}}
	m.list = []store.Camera{cam, {ID: "p", Kind: "browser"}}
	src, err := m.sources(cam)
	if err != nil || len(src) != 2 || src[1] != "ffmpeg:a#audio=opus" || strings.Contains(src[0], "k\"") {
		t.Fatal(src, err)
	}
	get := func(url string) (int, string) {
		resp, err := http.Get(url)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(body)
	}
	if code, body := get(src[0]); code != 200 || body != "picture of a with k" {
		t.Error(code, body)
	}
	base := strings.TrimSuffix(src[0], "a")
	for _, url := range []string{base + "p", base + "x", strings.Replace(src[0], m.secret, "guess", 1)} {
		if code, _ := get(url); code != 404 {
			t.Errorf("%s: %d", url, code)
		}
	}
}

// Web pages opened on this machine could otherwise have go2rtc run programs.
func TestControlNeedsThePassword(t *testing.T) {
	bin, err := filepath.Abs("../../.tools/go2rtc")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(bin); err != nil {
		t.Skip("go2rtc is missing")
	}
	port := func() int {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
		return l.Addr().(*net.TCPAddr).Port
	}
	m, err := New(Options{Binary: bin, FFmpeg: "/x/ffmpeg", Dir: t.TempDir(), APIPort: port(), RTSPPort: port(), WebRTCListen: "127.0.0.1:0", Cameras: camera.NewRegistry(camera.Phone{})})
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	over := make(chan struct{})
	go func() {
		m.Run(ctx, func() ([]store.Camera, error) { return []store.Camera{{ID: "a", Kind: "browser"}}, nil })
		close(over)
	}()
	defer func() { stop(); <-over }()
	if err := m.Ready(ctx); err != nil {
		t.Fatal(err)
	}
	if err := m.answers(); err != nil {
		t.Error("a healthy go2rtc looks dead:", err)
	}
	for _, path := range []string{"/api", "/api/config", "/api/restart", "/api/streams", "/api/webrtc"} {
		resp, err := http.Post(m.api(path, nil), "text/plain", strings.NewReader("streams: {}"))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized && resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s without the password: %d", path, resp.StatusCode)
		}
		req, _ := http.NewRequest("GET", m.api(path, nil), nil)
		req.SetBasicAuth(apiUser, m.password)
		if resp, err = http.DefaultClient.Do(req); err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if strings.Contains("/api/config /api/restart /api/streams", path) && path != "/api" && resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s is still there: %d", path, resp.StatusCode)
		}
	}
}
