package media

import (
	"context"
	"io"
	"net/http"
	"os"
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
