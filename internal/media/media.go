// Package media runs go2rtc, which receives every camera once and hands it to Doggofon and to the
// live view. Its control interface can start programs, so it only listens on this machine, wants a
// password and has hardly anything left; otherwise web pages opened here could use it, too.
package media

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/tyesty/doggofon/internal/camera"
	"github.com/tyesty/doggofon/internal/store"
)

const apiUser = "doggofon"

// Options configures the manager.
type Options struct {
	Binary, FFmpeg, Dir string
	APIPort, RTSPPort   int
	// WebRTCListen is the address for live video, e.g. ":8555" or "127.0.0.1:8555".
	WebRTCListen string
	// Candidates are further addresses for live video, needed when Doggofon runs in a container.
	Candidates []string
	// STUN are the servers that tell go2rtc its address on the internet.
	STUN []string
	// Cameras are the kinds of cameras.
	Cameras *camera.Registry
}

// Manager controls the go2rtc process.
type Manager struct {
	opt    Options
	client *http.Client
	reload chan struct{}
	// own is where go2rtc fetches the pictures of drivers that stream themselves. Only go2rtc
	// knows the secret in the address.
	own    net.Listener
	secret string
	// password opens the control interface of go2rtc.
	password string
	mu       sync.Mutex
	list     []store.Camera
	// failed is what was last written down about a camera that gives nothing.
	failed map[string]failure
	quiet  *quiet
}

// New prepares a manager.
func New(opt Options) (*Manager, error) {
	own, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	m := &Manager{opt: opt, client: &http.Client{Timeout: 15 * time.Second}, reload: make(chan struct{}, 1), own: own, secret: rand.Text(), password: rand.Text(), quiet: &quiet{out: os.Stderr}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{secret}/{id}", m.stream)
	go func() { _ = (&http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}).Serve(own) }()
	return m, nil
}

// stream has the driver of a camera fetch picture and sound.
func (m *Manager) stream(w http.ResponseWriter, r *http.Request) {
	if subtle.ConstantTimeCompare([]byte(r.PathValue("secret")), []byte(m.secret)) != 1 {
		http.NotFound(w, r)
		return
	}
	m.mu.Lock()
	i := slices.IndexFunc(m.list, func(c store.Camera) bool { return c.ID == r.PathValue("id") })
	var c store.Camera
	if i >= 0 {
		c = m.list[i]
	}
	m.mu.Unlock()
	d, err := m.opt.Cameras.Get(c.Kind)
	s, ok := d.(camera.Streamer)
	if err != nil || !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "video/mp2t")
	begin := time.Now()
	out := &flusher{w: w, rc: http.NewResponseController(w)}
	err = s.Stream(r.Context(), camera.Camera{ID: c.ID, Config: c.Config}, out)
	m.ended(c.ID, begin, out.last, err)
}

// sameAgain is how often the same failure is written down: a camera without power fails all the time.
const sameAgain = 10 * time.Minute

// ended writes down why a camera's stream is over. When go2rtc hung up, the time without data tells
// whether the camera had gone silent before.
func (m *Manager) ended(id string, begin, last time.Time, err error) {
	why := "nobody watches any more"
	if err != nil {
		why = err.Error()
	}
	if last.IsZero() {
		m.mu.Lock()
		f := m.failed[id]
		again := f.why == why && time.Since(f.at) < sameAgain
		if !again {
			if m.failed == nil {
				m.failed = map[string]failure{}
			}
			m.failed[id] = failure{why, time.Now()}
		}
		m.mu.Unlock()
		if !again {
			slog.Warn("camera gives nothing", "camera", id, "why", why)
		}
		return
	}
	m.mu.Lock()
	delete(m.failed, id)
	m.mu.Unlock()
	slog.Warn("camera stream ended", "camera", id, "why", why, "after", time.Since(begin).Round(time.Second), "silent", time.Since(last).Round(time.Second))
}

type failure struct {
	why string
	at  time.Time
}

// flusher sends every picture at once.
type flusher struct {
	w  io.Writer
	rc *http.ResponseController
	// last is when the camera last gave something.
	last time.Time
}

func (f *flusher) Write(p []byte) (int, error) {
	f.last = time.Now()
	n, err := f.w.Write(p)
	if err == nil {
		err = f.rc.Flush()
	}
	return n, err
}

// sources returns go2rtc's source list of a camera; empty when the device publishes by itself.
func (m *Manager) sources(c store.Camera) ([]string, error) {
	d, err := m.opt.Cameras.Get(c.Kind)
	if err != nil {
		return nil, err
	}
	src, err := d.Source(c.Config)
	switch {
	case err != nil:
		return nil, err
	case src.RTSP != "":
		// Checked again here, because go2rtc would also run programs.
		if err := camera.CheckURL(src.RTSP); err != nil {
			return nil, err
		}
		// The return channel would switch some cameras into talk mode.
		return []string{src.RTSP + "#backchannel=0"}, nil
	case src.File != "":
		if strings.ContainsAny(src.File, "\"'\\ \n#") {
			return nil, fmt.Errorf("unsupported characters in the file name")
		}
		return []string{fmt.Sprintf("exec:%s -hide_banner -v error -re -stream_loop -1 -i %s -c copy -rtsp_transport tcp -f rtsp {output}", m.opt.FFmpeg, src.File)}, nil
	case src.Own:
		if _, ok := d.(camera.Streamer); !ok {
			return nil, fmt.Errorf("the driver cannot stream")
		}
		// Browsers do not play AAC live; the second source turns it into Opus while somebody watches.
		return []string{fmt.Sprintf("http://%s/%s/%s", m.own.Addr(), m.secret, c.ID), "ffmpeg:" + c.ID + "#audio=opus"}, nil
	case !d.Info().Publishes:
		return nil, fmt.Errorf("the driver gives no source")
	}
	return []string{}, nil
}

func (m *Manager) writeConfig(cameras []store.Camera) (string, error) {
	streams := map[string][]string{}
	for _, c := range cameras {
		src, err := m.sources(c)
		if err != nil {
			slog.Warn("camera left out", "camera", c.ID, "err", err)
			continue
		}
		streams[c.ID] = src
	}
	ice := []any{}
	if len(m.opt.STUN) > 0 {
		ice = append(ice, map[string]any{"urls": m.opt.STUN})
	}
	cfg := map[string]any{
		// Without local_auth, nobody on this machine would need the password.
		"api": map[string]any{"listen": fmt.Sprintf("127.0.0.1:%d", m.opt.APIPort), "username": apiUser, "password": m.password,
			"local_auth": true, "allow_paths": []string{"/api", "/api/webrtc"}},
		"rtsp":    map[string]any{"listen": fmt.Sprintf("127.0.0.1:%d", m.opt.RTSPPort)},
		"webrtc":  map[string]any{"listen": m.opt.WebRTCListen, "ice_servers": ice, "candidates": m.opt.Candidates},
		"ffmpeg":  map[string]any{"bin": m.opt.FFmpeg},
		"exec":    map[string]any{"allow_paths": []string{m.opt.FFmpeg}},
		"log":     map[string]any{"level": "error"},
		"streams": streams,
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return "", err
	}
	// JSON is valid YAML. The file holds camera passwords.
	path := filepath.Join(m.opt.Dir, "go2rtc.yaml")
	return path, os.WriteFile(path, data, 0o600)
}

// Run keeps go2rtc alive until the context ends. The camera list is read at every start.
func (m *Manager) Run(ctx context.Context, cameras func() ([]store.Camera, error)) {
	for ctx.Err() == nil {
		reloaded, err := m.once(ctx, cameras)
		if ctx.Err() != nil || reloaded {
			continue
		}
		slog.Error("go2rtc stopped, starting again", "err", err)
		select {
		case <-ctx.Done():
		case <-time.After(2 * time.Second):
		}
	}
}

func (m *Manager) once(ctx context.Context, cameras func() ([]store.Camera, error)) (reloaded bool, err error) {
	list, err := cameras()
	if err != nil {
		return false, err
	}
	m.mu.Lock()
	m.list = list
	m.mu.Unlock()
	path, err := m.writeConfig(list)
	if err != nil {
		return false, err
	}
	m.endLeftover()
	run, stop := context.WithCancel(ctx)
	defer stop()
	cmd := exec.CommandContext(run, m.opt.Binary, "-config", path)
	cmd.Stderr = m.quiet
	// The environment of Doggofon holds secrets that go2rtc does not need.
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + m.opt.Dir, "TZ=" + os.Getenv("TZ")}
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 3 * time.Second
	if err := cmd.Start(); err != nil {
		return false, err
	}
	if err := os.WriteFile(m.pidFile(), []byte(strconv.Itoa(cmd.Process.Pid)), 0o600); err != nil {
		slog.Warn("pid file", "err", err)
	}
	defer os.Remove(m.pidFile())
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	dead := make(chan struct{})
	go m.watch(run, dead)
	select {
	case err := <-done:
		return false, err
	case <-dead:
		stop()
		<-done
		return false, errors.New("it no longer hands out pictures")
	case <-m.reload:
		stop()
		<-done
		return true, nil
	}
}

// How often go2rtc has to show that it still works, and how often it may fail.
var checkEvery, checkFails = 15 * time.Second, 3

// watch closes dead when go2rtc runs, but no longer answers. That happens after it ran out of
// connections.
func (m *Manager) watch(ctx context.Context, dead chan<- struct{}) {
	tick := time.NewTicker(checkEvery)
	defer tick.Stop()
	for failed := 0; failed < checkFails; {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		if err := m.answers(); err != nil {
			failed++
		} else {
			failed = 0
		}
	}
	close(dead)
}

// answers asks go2rtc for a sign of life where Doggofon gets its pictures.
func (m *Manager) answers() error {
	c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", m.opt.RTSPPort), 5*time.Second)
	if err != nil {
		return err
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := fmt.Fprintf(c, "OPTIONS rtsp://127.0.0.1:%d/ RTSP/1.0\r\nCSeq: 1\r\n\r\n", m.opt.RTSPPort); err != nil {
		return err
	}
	_, err = io.ReadFull(c, make([]byte, 4))
	return err
}

func (m *Manager) pidFile() string { return filepath.Join(m.opt.Dir, "go2rtc.pid") }

// endLeftover stops the go2rtc of a Doggofon that crashed; it would keep the ports and serve an old
// camera list. The process is only touched when it really is our go2rtc with our config.
func (m *Manager) endLeftover() {
	raw, err := os.ReadFile(m.pidFile())
	if err != nil {
		return
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil || pid <= 1 {
		return
	}
	out, err := exec.Command("ps", "-o", "command=", "-p", strconv.Itoa(pid)).Output()
	if err != nil || strings.TrimSpace(string(out)) != m.opt.Binary+" -config "+filepath.Join(m.opt.Dir, "go2rtc.yaml") {
		return
	}
	_ = syscall.Kill(pid, syscall.SIGTERM)
	time.Sleep(500 * time.Millisecond)
}

// Reload restarts go2rtc with the current camera list. Its own interface cannot be used for
// that: it refuses sources that run ffmpeg. The other cameras reconnect within seconds.
func (m *Manager) Reload() {
	select {
	case m.reload <- struct{}{}:
	default:
	}
}

// Ready waits until go2rtc answers.
func (m *Manager) Ready(ctx context.Context) error {
	for {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.api("/api", nil), nil)
		if err != nil {
			return err
		}
		req.SetBasicAuth(apiUser, m.password)
		if resp, err := m.client.Do(req); err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// StreamURL is the local address Doggofon analyses.
func (m *Manager) StreamURL(id string) string {
	return fmt.Sprintf("rtsp://127.0.0.1:%d/%s", m.opt.RTSPPort, id)
}

// Offer passes a WebRTC offer on and returns the answer. With publish the browser sends its
// camera, otherwise it watches.
func (m *Manager) Offer(ctx context.Context, id string, publish bool, sdp []byte) ([]byte, error) {
	key := "src"
	if publish {
		key = "dst"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, m.api("/api/webrtc", url.Values{key: {id}}), bytes.NewReader(sdp))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/sdp")
	req.SetBasicAuth(apiUser, m.password)
	resp, err := m.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode/100 != 2 {
		return nil, fmt.Errorf("go2rtc: %s", resp.Status)
	}
	return body, nil
}

func (m *Manager) api(path string, q url.Values) string {
	return fmt.Sprintf("http://127.0.0.1:%d%s?%s", m.opt.APIPort, path, q.Encode())
}
